// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/factory"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/comm/source/webhook"
	"github.com/gsoultan/hermod/pkg/infra/httpclient"
)

func (h *SourceHandler) RegisterSourceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/sources", h.ListSources)
	mux.HandleFunc("GET /api/sources/{id}", h.GetSource)
	mux.Handle("POST /api/sources", h.EditorOnly(h.CreateSource))
	mux.Handle("PUT /api/sources/{id}", h.EditorOnly(h.UpdateSource))
	mux.Handle("POST /api/sources/test", h.EditorOnly(h.TestSource))
	mux.Handle("POST /api/sources/discover/databases", h.EditorOnly(h.DiscoverDatabases))
	mux.Handle("POST /api/sources/discover/tables", h.EditorOnly(h.DiscoverTables))
	mux.Handle("POST /api/sources/discover/columns", h.EditorOnly(h.DiscoverSourceColumns))
	mux.Handle("POST /api/sources/discover/replication", h.EditorOnly(h.DiscoverReplication))
	mux.Handle("POST /api/sources/sample", h.EditorOnly(h.SampleSourceTable))
	mux.Handle("PUT /api/sources/{id}/sample", h.EditorOnly(h.StoreSourceSample))
	mux.Handle("POST /api/sources/query", h.EditorOnly(h.QuerySource))
	mux.Handle("POST /api/sources/upload", h.EditorOnly(h.UploadFile))
	mux.Handle("POST /api/proxy/fetch", h.EditorOnly(h.ProxyFetch))
	mux.Handle("DELETE /api/sources/{id}", h.EditorOnly(h.DeleteSource))
	mux.Handle("POST /api/sources/{id}/snapshot", h.EditorOnly(h.TriggerSnapshot))
	mux.HandleFunc("GET /api/sources/{id}/workflows", h.ListWorkflowsReferencingSource)
	mux.HandleFunc("GET /api/webhooks/requests", h.ListWebhookRequests)
	mux.Handle("POST /api/webhooks/requests/{id}/replay", h.EditorOnly(h.ReplayWebhookRequest))
}

func (h *SourceHandler) ListSources(w http.ResponseWriter, r *http.Request) {
	filter := h.ParseCommonFilter(r)
	role, vhosts := h.GetRoleAndVHosts(r)

	if filter.VHost != "" && role != storage.RoleAdministrator {
		if !h.HasVHostAccess(filter.VHost, vhosts) {
			h.JsonError(w, "Forbidden", http.StatusForbidden)
			return
		}
	}

	sources, total, err := h.Storage.ListSources(r.Context(), filter)
	if err != nil {
		h.JsonError(w, "Failed to list sources: "+err.Error(), http.StatusInternalServerError)
		return
	}

	if role != "" && role != storage.RoleAdministrator {
		filtered := []storage.Source{}
		for _, src := range sources {
			if h.HasVHostAccess(src.VHost, vhosts) {
				filtered = append(filtered, src)
			}
		}
		sources = filtered
	}

	for i := range sources {
		sources[i].Config = h.ConfigForCaller(r, sources[i].Config)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"data":  sources,
		"total": total,
	})
}

func (h *SourceHandler) GetSource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	src, err := h.Storage.GetSource(r.Context(), id)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			h.JsonError(w, "Source not found", http.StatusNotFound)
		} else {
			h.JsonError(w, "Failed to retrieve source: "+err.Error(), http.StatusInternalServerError)
		}
		return
	}

	role, vhosts := h.GetRoleAndVHosts(r)
	if role != "" && role != storage.RoleAdministrator {
		if !h.HasVHostAccess(src.VHost, vhosts) {
			h.JsonError(w, "Forbidden", http.StatusForbidden)
			return
		}
	}

	src.Config = h.ConfigForCaller(r, src.Config)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(src)
}

func (h *SourceHandler) CreateSource(w http.ResponseWriter, r *http.Request) {
	var src storage.Source
	if err := json.NewDecoder(r.Body).Decode(&src); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	if src.Name == "" || src.Type == "" || src.VHost == "" {
		h.JsonError(w, "Name, Type, and VHost are mandatory", http.StatusBadRequest)
		return
	}

	role, vhosts := h.GetRoleAndVHosts(r)
	if role != storage.RoleAdministrator {
		if !h.HasVHostAccess(src.VHost, vhosts) {
			h.JsonError(w, "Forbidden: you don't have access to this vhost", http.StatusForbidden)
			return
		}
	}

	src.ID = uuid.New().String()
	src.Active = true
	if err := h.Storage.CreateSource(r.Context(), src); err != nil {
		h.JsonError(w, "Failed to create source: "+err.Error(), http.StatusInternalServerError)
		return
	}

	h.RecordAuditLog(r, "INFO", "Created source "+src.Name, "create", "", src.ID, "", src)

	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(src)
}

func (h *SourceHandler) UpdateSource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	if err := h.checkActiveWorkflows(r.Context(), id); err != nil {
		h.JsonError(w, "Cannot update source: "+err.Error()+". Please stop the workflow first.", http.StatusConflict)
		return
	}

	// Fetch current source to compare CDC settings
	oldSrc, err := h.Storage.GetSource(r.Context(), id)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			h.JsonError(w, "Source not found", http.StatusNotFound)
		} else {
			h.JsonError(w, "Failed to get source: "+err.Error(), http.StatusInternalServerError)
		}
		return
	}

	var src storage.Source
	if err := json.NewDecoder(r.Body).Decode(&src); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	src.ID = id
	src = carryRuntimeColumns(src, oldSrc)

	role, vhosts := h.GetRoleAndVHosts(r)
	if role != storage.RoleAdministrator {
		if !h.HasVHostAccess(src.VHost, vhosts) {
			h.JsonError(w, "Forbidden: you don't have access to this vhost", http.StatusForbidden)
			return
		}
	}

	// Postgres CDC Protection Logic: prevent changing slot/publication but allow tracking tables.
	if oldSrc.Type == "postgres" && src.Type == "postgres" {
		oldUseCDC := oldSrc.Config["use_cdc"] == "true"
		newUseCDC := src.Config["use_cdc"] == "true"

		if oldUseCDC && newUseCDC {
			oldSlot := oldSrc.Config["slot_name"]
			newSlot := src.Config["slot_name"]
			oldPub := oldSrc.Config["publication_name"]
			newPub := src.Config["publication_name"]

			// If user tried to change slot or publication, revert them but allow the update
			// (so tracking tables change, but CDC infra remains fixed as requested).
			// This matches pgAdmin behavior where some fields are immutable during edit.
			if (newSlot != "" && newSlot != oldSlot) || (newPub != "" && newPub != oldPub) {
				src.Config["slot_name"] = oldSlot
				src.Config["publication_name"] = oldPub
			}
		}
	}

	if err := h.checkCDCFlipForQueryTargets(r.Context(), oldSrc, src); err != nil {
		h.JsonError(w, "Cannot update source: "+err.Error(), http.StatusConflict)
		return
	}

	if err := h.Registry.UpdateSource(r.Context(), src); err != nil {
		h.JsonError(w, "Failed to update source: "+err.Error(), http.StatusInternalServerError)
		return
	}

	h.RecordAuditLog(r, "INFO", "Updated source "+src.Name, "update", "", src.ID, "", src)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(src)
}

// StoreSourceSample records the payload last previewed from a source, which is
// what the editor builds a downstream node's field list from.
//
// Separate from UpdateSource because storing a sample is not an edit. The editor
// captures one as a side effect of opening a node, and routing that through the
// full update sent the browser's cached copy of every other column back with it,
// reverting a config change made since that copy was fetched.
//
// It also deliberately skips checkActiveWorkflows. That guard exists so a
// source's configuration cannot change under a running pipeline, and the sample
// column is not configuration — nothing in the engine reads it, only the editor
// does. Refusing to store a preview while a workflow runs meant the field list
// stayed empty on exactly the workflows an operator was most likely to be
// looking at.
func (h *SourceHandler) StoreSourceSample(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	var req struct {
		Sample string `json:"sample"`
	}
	r, cancel := handlers.WithPreviewDeadline(r)
	defer cancel()
	if !h.DecodeJSONBody(w, r, handlers.PreviewMaxBodyBytes, &req, "") {
		return
	}

	// Read the source first: the vhost it belongs to is what RBAC is checked
	// against, and a caller must not learn whether an id exists in a vhost it
	// cannot see by watching which error comes back.
	src, err := h.Storage.GetSource(r.Context(), id)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			h.JsonError(w, "Source not found", http.StatusNotFound)
		} else {
			h.JsonError(w, "Failed to get source: "+err.Error(), http.StatusInternalServerError)
		}
		return
	}

	role, vhosts := h.GetRoleAndVHosts(r)
	if role != storage.RoleAdministrator && !h.HasVHostAccess(src.VHost, vhosts) {
		h.JsonError(w, "Forbidden: you don't have access to this vhost", http.StatusForbidden)
		return
	}

	if err := h.Storage.UpdateSourceSample(r.Context(), id, req.Sample); err != nil {
		h.JsonError(w, "Failed to store sample: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// carryRuntimeColumns copies the runtime columns an update did not mention from
// the stored row onto the incoming one.
//
// State describes how far a source has read — a batch_sql `last_value`
// watermark, a Postgres CDC cursor — and storage.UpdateSource writes it on
// every update, so a body that never mentioned it used to overwrite the column
// with null. The clients that do this are not editing the cursor and have no
// business resetting it: useSourceForm.onSampleReady fires on every Test
// Connection, and the wizard's own save carries `sample` across but never
// `state`. The next scheduled run then replayed everything the source had
// already delivered, with nothing in the request or the response to say why.
// The bundle-import path in internal/workflow/transport/http/workflow.go has
// restored the stored State for this reason for a while; this is the same rule
// on the path the editor actually writes through.
//
// A nil map means the field was absent (or explicitly null, which decodes the
// same way and reads the same: "I am not telling you about state"). An empty
// object is how a caller says it means it, and clears the cursor.
func carryRuntimeColumns(src, oldSrc storage.Source) storage.Source {
	if src.State == nil {
		src.State = oldSrc.State
	}
	return src
}

func (h *SourceHandler) DeleteSource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx := r.Context()

	if err := h.checkActiveWorkflows(ctx, id); err != nil {
		h.JsonError(w, "Cannot delete source: "+err.Error()+". Please stop the workflow first.", http.StatusConflict)
		return
	}

	src, err := h.Storage.GetSource(ctx, id)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			h.JsonError(w, "Source not found", http.StatusNotFound)
		} else {
			h.JsonError(w, "Failed to get source: "+err.Error(), http.StatusInternalServerError)
		}
		return
	}

	// RBAC check
	role, vhosts := h.GetRoleAndVHosts(r)
	if role != storage.RoleAdministrator {
		if !h.HasVHostAccess(src.VHost, vhosts) {
			h.JsonError(w, "Forbidden", http.StatusForbidden)
			return
		}
	}

	wfs, _, err := h.Storage.ListWorkflows(ctx, storage.CommonFilter{})
	if err == nil {
		for _, wf := range wfs {
			for _, node := range wf.Nodes {
				if node.Type == "source" && node.RefID == id {
					if src.Config["use_cdc"] != "true" {
						h.JsonError(w, "Cannot delete source: it is used by workflow "+wf.Name, http.StatusConflict)
						return
					}
					if wf.Active {
						// Both errors were discarded, and the delete then
						// returned 204. A stop that failed left the engine
						// running against a source about to be deleted, and an
						// update that failed left the workflow marked active
						// while pointing at nothing — which the next worker sync
						// tries to start and cannot.
						if err := h.Registry.StopEngine(ctx, wf.ID); err != nil {
							h.JsonError(w, "cannot delete this source: workflow "+wf.Name+
								" is running on it and could not be stopped: "+err.Error(),
								http.StatusConflict)
							return
						}
						wf.Active = false
						wf.Status = "Stopped"
						if err := h.Storage.UpdateWorkflow(ctx, wf); err != nil {
							h.JsonError(w, "cannot delete this source: workflow "+wf.Name+
								" was stopped but could not be recorded as stopped: "+err.Error(),
								http.StatusInternalServerError)
							return
						}
					}
				}
			}
		}
	}

	if err := h.Storage.DeleteSource(ctx, id); err != nil {
		h.JsonError(w, "Failed to delete source: "+err.Error(), http.StatusInternalServerError)
		return
	}
	// The pool GetOrOpenDB holds for this source is unreachable now; without
	// this it, its idle connections and database/sql's opener goroutine stayed
	// until the process exited.
	if h.Registry != nil {
		h.Registry.CloseSourcePools(id)
	}

	h.RecordAuditLog(r, "INFO", "Deleted source "+src.Name, "delete", "", id, "", nil)
	w.WriteHeader(http.StatusNoContent)
}

func (h *SourceHandler) TriggerSnapshot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx := r.Context()

	src, err := h.Storage.GetSource(ctx, id)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			h.JsonError(w, "Source not found", http.StatusNotFound)
		} else {
			h.JsonError(w, "Failed to get source: "+err.Error(), http.StatusInternalServerError)
		}
		return
	}

	// RBAC check
	role, vhosts := h.GetRoleAndVHosts(r)
	if role != storage.RoleAdministrator {
		if !h.HasVHostAccess(src.VHost, vhosts) {
			h.JsonError(w, "Forbidden", http.StatusForbidden)
			return
		}
	}

	var req struct {
		Tables []string `json:"tables"`
	}
	// Not r.ContentLength > 0: behind a proxy that forwards the body chunked
	// it is -1, and the tables asked for were dropped.
	if !h.DecodeOptionalJSONBody(w, r, 1<<20, &req, "Invalid request body: ") {
		return
	}

	if err := h.Registry.TriggerSnapshot(ctx, id, req.Tables...); err != nil {
		h.JsonError(w, "Failed to trigger snapshot: "+err.Error(), http.StatusBadRequest)
		return
	}

	h.RecordAuditLog(r, "INFO", "Triggered snapshot for source "+src.Name, "snapshot", "", id, "", map[string]any{"tables": req.Tables})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "message": "Snapshot triggered successfully"})
}

// listWorkflowsReferencingSource returns workflows that reference the given source ID.
func (h *SourceHandler) ListWorkflowsReferencingSource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx := r.Context()

	src, err := h.Storage.GetSource(ctx, id)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			h.JsonError(w, "Source not found", http.StatusNotFound)
		} else {
			h.JsonError(w, "Failed to get source: "+err.Error(), http.StatusInternalServerError)
		}
		return
	}

	// RBAC check based on the source's vhost
	role, vhosts := h.GetRoleAndVHosts(r)
	if role != storage.RoleAdministrator {
		if !h.HasVHostAccess(src.VHost, vhosts) {
			h.JsonError(w, "Forbidden", http.StatusForbidden)
			return
		}
	}

	wfs, _, err := h.Storage.ListWorkflows(ctx, storage.CommonFilter{})
	if err != nil {
		h.JsonError(w, "Failed to list workflows: "+err.Error(), http.StatusInternalServerError)
		return
	}

	type wfRef struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Active bool   `json:"active"`
		Status string `json:"status"`
	}

	referencing := make([]wfRef, 0)
	for _, wf := range wfs {
		// Only include active workflows
		if !wf.Active {
			continue
		}
		// Enforce workflow-level RBAC by vhost for non-admins
		if role != storage.RoleAdministrator {
			if !h.HasVHostAccess(wf.VHost, vhosts) {
				continue
			}
		}
		for _, node := range wf.Nodes {
			if node.Type == "source" && node.RefID == id {
				referencing = append(referencing, wfRef{ID: wf.ID, Name: wf.Name, Active: wf.Active, Status: wf.Status})
				break
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"data": referencing})
}

func (h *SourceHandler) TestSource(w http.ResponseWriter, r *http.Request) {
	// Decode only the minimal fields required to test a source to avoid
	// strict coupling with storage.Source (which includes optional fields
	// like Sample that may vary in type across UIs).
	var req struct {
		Type   string           `json:"type"`
		VHost  string           `json:"vhost"`
		Config hermod.StringMap `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	if !h.AllowConnectorVHost(w, r, req.VHost) {
		return
	}
	cfg := factory.SourceConfig{Type: req.Type, VHost: req.VHost, Config: req.Config}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	if err := h.Registry.TestSource(ctx, cfg); err != nil {
		h.JsonError(w, "Test failed: "+err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (h *SourceHandler) DiscoverDatabases(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Type   string           `json:"type"`
		VHost  string           `json:"vhost"`
		Config hermod.StringMap `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	if !h.AllowConnectorVHost(w, r, req.VHost) {
		return
	}
	cfg := factory.SourceConfig{Type: req.Type, VHost: req.VHost, Config: req.Config}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	dbs, err := h.Registry.DiscoverDatabases(ctx, cfg)
	if err != nil {
		h.JsonError(w, "Discovery failed: "+err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(dbs)
}

func (h *SourceHandler) DiscoverTables(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Type   string           `json:"type"`
		VHost  string           `json:"vhost"`
		Config hermod.StringMap `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	if !h.AllowConnectorVHost(w, r, req.VHost) {
		return
	}
	cfg := factory.SourceConfig{Type: req.Type, VHost: req.VHost, Config: req.Config}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	tables, err := h.Registry.DiscoverTables(ctx, cfg)
	if err != nil {
		h.JsonError(w, "Discovery failed: "+err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(tables)
}

func (h *SourceHandler) DiscoverSourceColumns(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Source struct {
			Type   string           `json:"type"`
			VHost  string           `json:"vhost"`
			Config hermod.StringMap `json:"config"`
		} `json:"source"`
		Table string `json:"table"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	if !h.AllowConnectorVHost(w, r, req.Source.VHost) {
		return
	}
	cfg := factory.SourceConfig{Type: req.Source.Type, VHost: req.Source.VHost, Config: req.Source.Config}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	columns, err := h.Registry.DiscoverSourceColumns(ctx, cfg, req.Table)
	if err != nil {
		h.JsonError(w, "Discovery failed: "+err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(columns)
}

// DiscoverReplication returns the existing logical replication slots and
// publications for a CDC source so the user can reuse one or create a new one.
func (h *SourceHandler) DiscoverReplication(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Type   string           `json:"type"`
		VHost  string           `json:"vhost"`
		Config hermod.StringMap `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	if !h.AllowConnectorVHost(w, r, req.VHost) {
		return
	}
	cfg := factory.SourceConfig{Type: req.Type, VHost: req.VHost, Config: req.Config}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	slots, err := h.Registry.DiscoverReplicationSlots(ctx, cfg)
	if err != nil {
		h.JsonError(w, "Discovery failed: "+err.Error(), http.StatusBadRequest)
		return
	}

	publications, err := h.Registry.DiscoverPublications(ctx, cfg)
	if err != nil {
		h.JsonError(w, "Discovery failed: "+err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"slots":        slots,
		"publications": publications,
	})
}

func (h *SourceHandler) SampleSourceTable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Source struct {
			Type   string           `json:"type"`
			VHost  string           `json:"vhost"`
			Config hermod.StringMap `json:"config"`
		} `json:"source"`
		Table string `json:"table"`
	}
	if !h.DecodeJSONBody(w, r, handlers.PreviewMaxBodyBytes, &req, "") {
		return
	}

	if !h.AllowConnectorVHost(w, r, req.Source.VHost) {
		return
	}
	cfg := factory.SourceConfig{Type: req.Source.Type, VHost: req.Source.VHost, Config: req.Source.Config}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	msg, err := h.Registry.SampleTable(ctx, cfg, req.Table)
	if err != nil {
		h.JsonError(w, "Sampling failed: "+err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(msg)
}

func (h *SourceHandler) QuerySource(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Config     factory.SourceConfig `json:"config"`
		Query      string               `json:"query"`
		SampleData map[string]any       `json:"sampleData"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.JsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}
	if !h.AllowConnectorVHost(w, r, req.Config.VHost) {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	results, err := h.Registry.ExecuteSQL(ctx, req.Config, req.Query, req.SampleData)
	if err != nil {
		h.JsonError(w, "Query failed: "+err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(results)
}

const (
	// proxyFetchMaxRequestBytes caps a ProxyFetch request: a URL, a method and
	// a few headers.
	proxyFetchMaxRequestBytes int64 = 64 << 10
	// proxyFetchMaxResponseBytes caps what ProxyFetch reads from its target.
	proxyFetchMaxResponseBytes int64 = 4 << 20
)

// proxyFetchClient is the client ProxyFetch calls out with. It refuses
// private addresses; tests swap it to reach an httptest server.
var proxyFetchClient = httpclient.DefaultClient

func (h *SourceHandler) ProxyFetch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL     string            `json:"url"`
		Method  string            `json:"method"`
		Headers map[string]string `json:"headers"`
	}
	if !h.DecodeJSONBody(w, r, proxyFetchMaxRequestBytes, &req, "") {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	hreq, _ := http.NewRequestWithContext(ctx, req.Method, req.URL, nil)
	for k, v := range req.Headers {
		hreq.Header.Set(k, v)
	}

	resp, err := proxyFetchClient.Do(hreq)
	if err != nil {
		h.JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer resp.Body.Close()

	// One byte past the cap tells an oversized response from one exactly at it.
	body, err := io.ReadAll(io.LimitReader(resp.Body, proxyFetchMaxResponseBytes+1))
	if err != nil {
		h.JsonError(w, "Failed to read the response: "+err.Error(), http.StatusBadGateway)
		return
	}
	if int64(len(body)) > proxyFetchMaxResponseBytes {
		h.JsonError(w, fmt.Sprintf("The response exceeds the %d-byte limit", proxyFetchMaxResponseBytes),
			http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"body": string(body),
	})
}

// webhookVHosts answers, for each webhook path, the vhost of the source that
// listens on it. What a webhook received belongs to that vhost.
func (h *SourceHandler) webhookVHosts(ctx context.Context) (map[string]string, error) {
	sources, _, err := h.Storage.ListSources(ctx, storage.CommonFilter{})
	if err != nil {
		return nil, err
	}
	paths := make(map[string]string)
	for _, src := range sources {
		if src.Type != "webhook" {
			continue
		}
		if p := src.Config["path"]; p != "" {
			paths[p] = src.VHost
		}
	}
	return paths, nil
}

// ListWebhookRequests serves what webhooks received, to a signed-in caller and
// only for the vhosts that caller may see. An administrator sees all of it,
// including the history of a path whose source has since been deleted.
func (h *SourceHandler) ListWebhookRequests(w http.ResponseWriter, r *http.Request) {
	role, vhosts := h.GetRoleAndVHosts(r)
	if role == "" {
		h.JsonError(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	filter := storage.WebhookRequestFilter{
		CommonFilter: h.ParseCommonFilter(r),
		Path:         r.URL.Query().Get("path"),
	}

	var (
		requests []storage.WebhookRequest
		total    int
		err      error
	)
	switch role {
	case storage.RoleAdministrator:
		requests, total, err = h.Storage.ListWebhookRequests(r.Context(), filter)
	default:
		var owners map[string]string
		if owners, err = h.webhookVHosts(r.Context()); err != nil {
			break
		}
		if filter.Path != "" {
			vhost, known := owners[filter.Path]
			if !known || !h.HasVHostAccess(vhost, vhosts) {
				h.JsonError(w, "Forbidden: you don't have access to this webhook", http.StatusForbidden)
				return
			}
			requests, total, err = h.Storage.ListWebhookRequests(r.Context(), filter)
			break
		}
		requests, total, err = h.listVisibleWebhookRequests(r.Context(), filter, owners, vhosts)
	}
	if err != nil {
		h.JsonError(w, "Failed to list webhook requests: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if requests == nil {
		requests = []storage.WebhookRequest{}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"data":  requests,
		"total": total,
	})
}

// listVisibleWebhookRequests is the history with no path named, for a caller
// who is not an administrator: the newest requests across the webhooks of the
// vhosts they may see. The store keeps a bounded history per path, so reading
// each path's newest page and merging them is a bounded amount of work.
func (h *SourceHandler) listVisibleWebhookRequests(ctx context.Context, filter storage.WebhookRequestFilter, owners map[string]string, vhosts []string) ([]storage.WebhookRequest, int, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	page := max(filter.Page, 1)
	var (
		all   []storage.WebhookRequest
		total int
	)
	for path, vhost := range owners {
		if !h.HasVHostAccess(vhost, vhosts) {
			continue
		}
		one := filter
		one.Path = path
		one.Page = 1
		one.Limit = page * limit
		got, n, err := h.Storage.ListWebhookRequests(ctx, one)
		if err != nil {
			return nil, 0, err
		}
		all = append(all, got...)
		total += n
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Timestamp.After(all[j].Timestamp) })
	start := min((page-1)*limit, len(all))
	end := min(start+limit, len(all))
	return all[start:end], total, nil
}

func (h *SourceHandler) ReplayWebhookRequest(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	req, err := h.Storage.GetWebhookRequest(r.Context(), id)
	if err != nil {
		h.JsonError(w, "Webhook request not found", http.StatusNotFound)
		return
	}
	// Held to the vhost of the webhook it was sent to, and answered as missing
	// otherwise: an id must not tell a caller that another vhost's request
	// exists.
	if role, vhosts := h.GetRoleAndVHosts(r); role != storage.RoleAdministrator {
		owners, err := h.webhookVHosts(r.Context())
		if err != nil {
			h.JsonError(w, "Failed to replay webhook request: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if vhost, known := owners[req.Path]; !known || !h.HasVHostAccess(vhost, vhosts) {
			h.JsonError(w, "Webhook request not found", http.StatusNotFound)
			return
		}
	}

	msg := message.AcquireMessage()
	msg.SetID(uuid.New().String())
	msg.SetOperation(hermod.OpCreate)
	msg.SetTable("webhook")
	msg.SetAfter(req.Body)
	msg.SetMetadata("webhook_path", req.Path)
	msg.SetMetadata("http_method", req.Method)
	msg.SetMetadata("replayed", "true")
	msg.SetMetadata("original_request_id", req.ID)

	if err := webhook.Dispatch(req.Path, msg); err != nil {
		// Attempt to wake up workflow if it was parked
		if h.WakeUpWorkflow(r.Context(), "webhook", req.Path) {
			if err := webhook.Dispatch(req.Path, msg); err == nil {
				goto dispatched
			}
		}
		message.ReleaseMessage(msg)
		h.JsonError(w, "Failed to dispatch replayed webhook: "+err.Error(), http.StatusInternalServerError)
		return
	}

dispatched:
	h.RecordAuditLog(r, "INFO", "Replayed webhook request "+id, "replay", "", "", "", req)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "dispatched", "id": msg.ID()})
}

// checkCDCFlipForQueryTargets refuses an update that switches CDC on for a
// source a running workflow queries rather than streams.
//
// checkActiveWorkflows above protects a source held in a source node's RefID.
// That is only one of the ways a workflow names one: a db_lookup holds its
// source in the node config under sourceId, and a batch_sql source holds its
// database in source_id. Both of those are query targets, and the engine
// refuses to query a CDC source -- so switching the flag on breaks the workflow
// on its next message, from an edit that looks unrelated to it.
//
// Only active workflows. Nothing is running against a stopped one, and the
// validation panel will report it before it starts again.
func (h *SourceHandler) checkCDCFlipForQueryTargets(ctx context.Context, oldSrc, newSrc storage.Source) error {
	// Only a transition into CDC is a new break. Leaving it on, or turning it
	// off, cannot take away something that was working.
	if !hermod.SourceUsesCDC(newSrc.Config) || hermod.SourceUsesCDC(oldSrc.Config) {
		return nil
	}
	if hermod.SourceAllowsDirectQueries(newSrc.Type, newSrc.Config) {
		return nil
	}

	wfs, _, err := h.Storage.ListWorkflows(ctx, storage.CommonFilter{})
	if err != nil {
		return err
	}

	// Resolves a source node's ref to the database a batch_sql source borrows.
	// Memoised: every workflow is walked, and installs share sources between
	// them, so the uncached form is a read per source node per workflow.
	delegates := map[string]string{}
	delegateOf := func(id string) string {
		if d, ok := delegates[id]; ok {
			return d
		}
		delegate := ""
		if src, err := h.Storage.GetSource(ctx, id); err == nil && src.Type == "batch_sql" {
			delegate = src.Config["source_id"]
		}
		delegates[id] = delegate
		return delegate
	}

	for _, wf := range wfs {
		if !wf.Active {
			continue
		}
		if storage.WorkflowQueriesSource(wf, newSrc.ID, delegateOf) {
			return fmt.Errorf("workflow %q runs queries against this source, which needs CDC off; stop that workflow or point it at a different source first", wf.Name)
		}
	}
	return nil
}

func (h *SourceHandler) checkActiveWorkflows(ctx context.Context, sourceID string) error {
	wfs, _, err := h.Storage.ListWorkflows(ctx, storage.CommonFilter{})
	if err != nil {
		return err
	}
	for _, wf := range wfs {
		if !wf.Active {
			continue
		}
		for _, node := range wf.Nodes {
			if node.Type == "source" && node.RefID == sourceID {
				return fmt.Errorf("source is used by active workflow %q", wf.Name)
			}
		}
	}
	return nil
}
