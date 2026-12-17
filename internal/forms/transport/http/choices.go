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
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/forms/options"
	"github.com/gsoultan/hermod/internal/storage"
)

// choices are a choice field's options as value and label: loaded from its
// API or database when it has one, else the list typed in the builder, where
// the value is the label.
func (f FormField) choices() []options.Option {
	if f.OptionsSource.Dynamic() {
		return f.loaded
	}
	out := make([]options.Option, len(f.Options))
	for i, o := range f.Options {
		out[i] = options.Option{Value: o, Label: o}
	}
	return out
}

// offers reports whether value is one of the field's choices. A field with
// no choices at all takes any value, as it always has.
func (f FormField) offers(value string) bool {
	if f.OptionsSource.Dynamic() {
		for _, o := range f.loaded {
			if o.Value == value {
				return true
			}
		}
		return false
	}
	if len(f.Options) == 0 {
		return true
	}
	for _, o := range f.Options {
		if o == value {
			return true
		}
	}
	return false
}

// loadChoices loads the choices of every field that takes them from an API
// or a database. When rendering, a field whose choices fail to load is drawn
// with a notice; when checking a submission (strict), the submission is
// refused, since its answer cannot be checked.
func (h *FormHandler) loadChoices(ctx context.Context, vhost string, fields []FormField, strict bool) ([]FormField, error) {
	for i, f := range fields {
		if !f.OptionsSource.Dynamic() {
			continue
		}
		opts, err := h.options.Resolve(ctx, vhost, *f.OptionsSource)
		if err != nil {
			// The reason may name the API or the database: it goes to the log,
			// and the visitor is told only that the choices did not load.
			slog.Warn("form: loading a field's choices failed", "field", f.Name, "kind", f.OptionsSource.Kind, "error", err)
			if strict {
				return nil, errAnswer{msg: fieldTitle(f) + ": the choices could not be loaded to check your answer; please try again shortly"}
			}
			fields[i].loadFailed = true
			continue
		}
		fields[i].loaded = opts
	}
	return fields, nil
}

// optionsTestRequest is the builder's Test button: a source not yet saved.
type optionsTestRequest struct {
	VHost  string         `json:"vhost"`
	Source options.Source `json:"source"`
}

// maxTestOptions is how many choices the Test button shows.
const maxTestOptions = 100

// TestOptions loads a field's choices now, past the cache, for the builder to
// show. It reads the vhost's secrets and connections, so the caller must be
// allowed in that vhost.
func (h *FormHandler) TestOptions(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var req optionsTestRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.JsonError(w, "the request could not be read", http.StatusBadRequest)
		return
	}
	if !h.AllowConnectorVHost(w, r, req.VHost) {
		return
	}
	opts, err := h.options.Load(r.Context(), req.VHost, req.Source)
	if err != nil {
		h.JsonError(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"options": opts[:min(len(opts), maxTestOptions)], "count": len(opts)})
}

// registryLink reads the handler's registry when it is needed: setup can
// replace it after the form handler was built.
type registryLink struct{ h *handlers.Handler }

func (l registryLink) GetSourceConfig(ctx context.Context, id string) (storage.Source, error) {
	if l.h.Registry == nil {
		return storage.Source{}, errors.New("no registry")
	}
	return l.h.Registry.GetSourceConfig(ctx, id)
}

func (l registryLink) GetOrOpenDBByID(ctx context.Context, id string) (*sql.DB, string, error) {
	if l.h.Registry == nil {
		return nil, "", errors.New("no registry")
	}
	return l.h.Registry.GetOrOpenDBByID(ctx, id)
}

func (l registryLink) ResolveSecrets(ctx context.Context, vhost string, cfg map[string]string) (map[string]string, error) {
	if l.h.Registry == nil {
		return cfg, nil
	}
	return l.h.Registry.ResolveSecrets(ctx, vhost, cfg)
}
