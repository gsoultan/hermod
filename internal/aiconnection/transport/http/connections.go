// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package http is the REST surface of the vhost AI connections: saving,
// testing and deleting them, the vhost's data residency rule, and the route a
// worker reads both from.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gsoultan/hermod/internal/aiconnection"
	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai"
	"github.com/gsoultan/hermod/pkg/llm/connections"
)

const (
	maxBody = 64 << 10
	// testTimeout bounds a test, which waits for a model to answer.
	testTimeout = 45 * time.Second
	// workflowPage is how many workflows are read at a time to find the ones
	// that use a connection.
	workflowPage = 200
)

// Handler serves the AI connection routes.
type Handler struct {
	*handlers.Handler
}

// NewHandler wraps the shared API handler.
func NewHandler(h *handlers.Handler) *Handler {
	return &Handler{Handler: h}
}

// RegisterRoutes mounts the routes. Writes are behind EditorOnly or
// AdminOnly, and access() then checks the vhost in the path, which a role
// wrapper cannot. The worker route answers a worker's token only.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/vhosts/{vhost}/ai/connections", h.List)
	mux.Handle("PUT /api/vhosts/{vhost}/ai/connections/{name}", h.EditorOnly(h.Put))
	mux.Handle("DELETE /api/vhosts/{vhost}/ai/connections/{name}", h.EditorOnly(h.Delete))
	mux.Handle("POST /api/vhosts/{vhost}/ai/connections/test", h.EditorOnly(h.Test))
	mux.Handle("PUT /api/vhosts/{vhost}/ai/residency", h.AdminOnly(h.PutResidency))
	mux.HandleFunc("GET /api/worker/vhosts/{vhost}/ai/settings", h.WorkerSettings)
}

// service is the registry's when there is a registry, so a save applies at
// once to the calls this process makes; before setup there is none, and a
// service over the API's storage reads and writes the same rows.
func (h *Handler) service() *aiconnection.Service {
	if h.Registry != nil {
		return h.Registry.AIConnections()
	}
	return aiconnection.NewService(func() any { return h.Storage })
}

// access answers who is asking about which vhost, and refuses anyone who may
// not: reading needs any role on the vhost, changing needs at least Editor.
func (h *Handler) access(w http.ResponseWriter, r *http.Request, write bool) (string, *storage.User, bool) {
	user, _ := r.Context().Value(handlers.UserContextKey).(*storage.User)
	if user == nil {
		h.JsonError(w, "Forbidden", http.StatusForbidden)
		return "", nil, false
	}
	if write && user.Role != storage.RoleAdministrator && user.Role != storage.RoleEditor {
		h.JsonError(w, "Forbidden: this needs the Editor role", http.StatusForbidden)
		return "", nil, false
	}
	vhost := r.PathValue("vhost")
	if vhost == "" || vhost == "all" {
		h.JsonError(w, "AI connections belong to one vhost: name it", http.StatusBadRequest)
		return "", nil, false
	}
	if user.Role != storage.RoleAdministrator && !h.HasVHostAccess(vhost, user.VHosts) {
		h.JsonError(w, "Forbidden: you do not have access to this vhost", http.StatusForbidden)
		return "", nil, false
	}
	return vhost, user, true
}

// refusal is a change that is turned down with a status of its own.
type refusal struct {
	status  int
	message string
}

func (e *refusal) Error() string { return e.message }

func (h *Handler) fail(w http.ResponseWriter, err error, what string) {
	var ref *refusal
	switch {
	case errors.As(err, &ref):
		h.JsonError(w, ref.message, ref.status)
	case errors.Is(err, storage.ErrAISettingsUnsupported):
		h.JsonError(w, err.Error(), http.StatusNotImplemented)
	case errors.Is(err, storage.ErrAISettingsConflict):
		h.JsonError(w, err.Error()+"; try again", http.StatusConflict)
	default:
		h.JsonError(w, what, http.StatusInternalServerError)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// workflowRef names a workflow that uses a connection.
type workflowRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// connectionView is a connection with what the rule makes of it.
type connectionView struct {
	connections.Connection
	// Place is where its calls are handled: "self-hosted", a region, a group
	// of regions, or empty when that cannot be told.
	Place string `json:"place"`
	// Allowed is whether the vhost's data residency rule lets data go there.
	Allowed bool `json:"allowed"`
	// UsedBy are the vhost's workflows with a step on this connection.
	UsedBy []workflowRef `json:"used_by"`
}

// view is a vhost's AI connections and its rule.
type view struct {
	VHost       string             `json:"vhost"`
	Residency   connections.Policy `json:"residency"`
	Connections []connectionView   `json:"connections"`
}

func (h *Handler) view(ctx context.Context, a storage.AISettings) (view, error) {
	used, err := h.usedBy(ctx, a.VHost)
	if err != nil {
		return view{}, err
	}
	v := view{VHost: a.VHost, Residency: a.Residency, Connections: make([]connectionView, 0, len(a.Connections))}
	for _, c := range a.Connections {
		place := connections.Locate(c.Spec(), c.DeclaredLocation)
		refs := used[c.Name]
		if refs == nil {
			refs = []workflowRef{}
		}
		v.Connections = append(v.Connections, connectionView{Connection: c, Place: place, Allowed: a.Residency.Allows(place), UsedBy: refs})
	}
	slices.SortFunc(v.Connections, func(a, b connectionView) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return v, nil
}

// usedBy finds the workflows of vhost, and only of vhost, that use each
// connection.
func (h *Handler) usedBy(ctx context.Context, vhost string) (map[string][]workflowRef, error) {
	out := map[string][]workflowRef{}
	filter := storage.CommonFilter{VHost: vhost, Limit: workflowPage}
	if vhost == aiconnection.DefaultVHost {
		filter.VHost = "" // a workflow that names no vhost is the default one's too
	}
	for seen := 0; ; {
		filter.Page++
		wfs, total, err := h.Storage.ListWorkflows(ctx, filter)
		if err != nil {
			return nil, fmt.Errorf("listing the workflows of vhost %q: %w", vhost, err)
		}
		for _, wf := range wfs {
			if wf.VHost != vhost && (wf.VHost != "" || vhost != aiconnection.DefaultVHost) {
				continue
			}
			for _, name := range aiconnection.Uses(wf) {
				out[name] = append(out[name], workflowRef{ID: wf.ID, Name: wf.Name})
			}
		}
		if seen += len(wfs); len(wfs) == 0 || seen >= total {
			return out, nil
		}
	}
}

// answer writes the vhost's settings as they are after a change.
func (h *Handler) answer(w http.ResponseWriter, r *http.Request, a storage.AISettings) {
	v, err := h.view(r.Context(), a)
	if err != nil {
		h.fail(w, err, "Failed to read the AI connections")
		return
	}
	writeJSON(w, v)
}

// List returns the vhost's connections and its rule. Keys are names of
// secrets; no secret's value is ever here.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	vhost, _, ok := h.access(w, r, false)
	if !ok {
		return
	}
	a, err := h.service().Load(r.Context(), vhost)
	if err != nil {
		h.fail(w, err, "Failed to read the AI connections")
		return
	}
	h.answer(w, r, a)
}

// Put creates or replaces the connection named in the path.
func (h *Handler) Put(w http.ResponseWriter, r *http.Request) {
	vhost, user, ok := h.access(w, r, true)
	if !ok {
		return
	}
	c, ok := h.readConnection(w, r)
	if !ok {
		return
	}
	c.Name = r.PathValue("name")
	c.UpdatedBy, c.UpdatedAt = user.Username, time.Now().UTC()
	if err := c.Validate(); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	a, err := h.service().Update(r.Context(), vhost, user.Username, func(s *connections.Settings) error {
		i := slices.IndexFunc(s.Connections, func(o connections.Connection) bool { return o.Name == c.Name })
		var old connections.Connection
		if i >= 0 {
			old = s.Connections[i]
		}
		if err := mayDeclare(user, old, c); err != nil {
			return err
		}
		if i >= 0 {
			s.Connections[i] = c
			return nil
		}
		if len(s.Connections) >= connections.MaxConnections {
			return &refusal{http.StatusBadRequest, fmt.Sprintf("a vhost may hold at most %d AI connections", connections.MaxConnections)}
		}
		s.Connections = append(s.Connections, c)
		return nil
	})
	if err != nil {
		h.fail(w, err, "Failed to save the AI connection")
		return
	}
	h.RecordAuditLog(r, "INFO", fmt.Sprintf("Saved AI connection %q of vhost %s", c.Name, vhost), "update", vhost, "vhost", "", map[string]any{
		"ai_connection": c,
	})
	h.answer(w, r, a)
}

// mayDeclare keeps an administrator's word about a connection the
// administrator's: an Editor may neither say where a provider handles data nor
// point a connection that has been vouched for at another one.
func mayDeclare(user *storage.User, old, c connections.Connection) error {
	if user.Role == storage.RoleAdministrator {
		return nil
	}
	if old.DeclaredLocation != c.DeclaredLocation {
		return &refusal{http.StatusForbidden, "Forbidden: only an administrator can say where a connection handles data"}
	}
	if old.DeclaredLocation == "" {
		return nil
	}
	a, b := old.Spec(), c.Spec()
	a.Model, b.Model, a.MaxConcurrency, b.MaxConcurrency = "", "", 0, 0
	a.JSONMode, b.JSONMode = "", ""
	if a.Kind != b.Kind || a.BaseURL != b.BaseURL || a.APIKey != b.APIKey || a.AccessKeyID != b.AccessKeyID ||
		a.Region != b.Region || a.Project != b.Project || a.AuthHeader != b.AuthHeader {
		return &refusal{http.StatusForbidden, "Forbidden: an administrator has said where this connection handles data, " +
			"so only an administrator can change its provider, address, region or key"}
	}
	return nil
}

func (h *Handler) readConnection(w http.ResponseWriter, r *http.Request) (connections.Connection, bool) {
	var c connections.Connection
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&c); err != nil {
		h.JsonError(w, "the request body must be a JSON AI connection", http.StatusBadRequest)
		return c, false
	}
	for _, f := range []*string{
		&c.Name, &c.Provider, &c.Model, &c.BaseURL, &c.APIKey, &c.AccessKeyID, &c.Region, &c.Project,
		&c.AuthHeader, &c.JSONMode, &c.DeclaredLocation,
	} {
		*f = strings.TrimSpace(*f)
	}
	return c, true
}

// Delete removes a connection no workflow uses. A step whose connection is
// gone fails on every message, so one in use is refused, with the workflows.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	vhost, user, ok := h.access(w, r, true)
	if !ok {
		return
	}
	name := r.PathValue("name")
	used, err := h.usedBy(r.Context(), vhost)
	if err != nil {
		h.fail(w, err, "Failed to read the vhost's workflows")
		return
	}
	if refs := used[name]; len(refs) > 0 {
		names := make([]string, 0, len(refs))
		for _, ref := range refs {
			names = append(names, ref.Name)
		}
		h.JsonError(w, fmt.Sprintf("%q is used by %s. Choose another connection in those workflows first.", name, strings.Join(names, ", ")), http.StatusConflict)
		return
	}
	a, err := h.service().Update(r.Context(), vhost, user.Username, func(s *connections.Settings) error {
		if _, ok := s.Find(name); !ok {
			return &refusal{http.StatusNotFound, "this vhost has no AI connection of that name"}
		}
		s.Connections = slices.DeleteFunc(s.Connections, func(c connections.Connection) bool { return c.Name == name })
		return nil
	})
	if err != nil {
		h.fail(w, err, "Failed to delete the AI connection")
		return
	}
	h.RecordAuditLog(r, "INFO", fmt.Sprintf("Deleted AI connection %q of vhost %s", name, vhost), "delete", vhost, "vhost", "", map[string]any{
		"ai_connection": name,
	})
	h.answer(w, r, a)
}

// PutResidency replaces the vhost's data residency rule.
func (h *Handler) PutResidency(w http.ResponseWriter, r *http.Request) {
	vhost, user, ok := h.access(w, r, true)
	if !ok {
		return
	}
	if user.Role != storage.RoleAdministrator {
		h.JsonError(w, "Forbidden: only an administrator can change where data may go", http.StatusForbidden)
		return
	}
	var p connections.Policy
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&p); err != nil {
		h.JsonError(w, "the request body must be a JSON data residency rule", http.StatusBadRequest)
		return
	}
	for i := range p.Regions {
		p.Regions[i] = strings.ToLower(strings.TrimSpace(p.Regions[i]))
	}
	slices.Sort(p.Regions)
	p.Regions = slices.Compact(p.Regions)
	if err := p.Validate(); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	var before connections.Policy
	a, err := h.service().Update(r.Context(), vhost, user.Username, func(s *connections.Settings) error {
		before, s.Residency = s.Residency, p
		return nil
	})
	if err != nil {
		h.fail(w, err, "Failed to save the data residency rule")
		return
	}
	h.RecordAuditLog(r, "INFO", fmt.Sprintf("Set where vhost %s may send data for AI to: %s", vhost, p.Describe()), "update", vhost, "vhost", "", map[string]any{
		"ai_residency": p, "ai_residency_before": before,
	})
	h.answer(w, r, a)
}

// testResult is how a test went. A provider that refused is an answer, not a
// failed request, so it comes back with ok false.
type testResult struct {
	OK        bool   `json:"ok"`
	Model     string `json:"model,omitempty"`
	LatencyMS int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

// Test sends one small request over the connection in the body, saved or not,
// as a step of the vhost would: with its secrets, under its rule, and counted
// in its budget.
func (h *Handler) Test(w http.ResponseWriter, r *http.Request) {
	vhost, user, ok := h.access(w, r, true)
	if !ok {
		return
	}
	c, ok := h.readConnection(w, r)
	if !ok {
		return
	}
	if c.Name == "" {
		c.Name = "new connection"
	}
	if err := c.Validate(); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	a, err := h.service().Load(r.Context(), vhost)
	if err != nil {
		h.fail(w, err, "Failed to read the AI connections")
		return
	}
	old, _ := a.Find(c.Name)
	if err := mayDeclare(user, old, c); err != nil {
		h.fail(w, err, "Failed to test the AI connection")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), testTimeout)
	defer cancel()
	scope := message.AcquireMessage()
	defer message.ReleaseMessage(scope)
	scope.SetVHost(vhost)
	started := time.Now()
	resp, err := genai.TestConnection(ctx, scope, c, a.Residency)
	res := testResult{OK: err == nil, Model: resp.Model, LatencyMS: time.Since(started).Milliseconds()}
	if err != nil {
		res.Error = err.Error()
	}
	h.RecordAuditLog(r, "INFO", fmt.Sprintf("Tested AI connection %q of vhost %s", c.Name, vhost), "test", vhost, "vhost", "", map[string]any{
		"provider": c.Provider, "model": c.Model, "ok": res.OK,
	})
	writeJSON(w, res)
}

// WorkerSettings gives a worker the vhost's connections and rule. It holds
// names of secrets, which the worker reads the way it reads every other.
func (h *Handler) WorkerSettings(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(handlers.UserContextKey).(*storage.User)
	if user == nil || !strings.HasPrefix(user.ID, "worker:") {
		h.JsonError(w, "Forbidden: only a worker uses this route", http.StatusForbidden)
		return
	}
	s, err := h.service().AISettings(r.Context(), r.PathValue("vhost"))
	if err != nil {
		h.fail(w, err, "Failed to read the AI connections")
		return
	}
	writeJSON(w, s)
}
