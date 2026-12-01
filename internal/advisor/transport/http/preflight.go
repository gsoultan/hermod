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
	"net/http"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/advisor/preflight"
	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/storage"
)

// PreflightHandler checks a source's database for change capture before it
// is saved.
type PreflightHandler struct {
	*handlers.Handler

	// run is set by tests; nil connects through the registry.
	run func(ctx context.Context, src storage.Source) (preflight.Report, error)
}

// NewPreflightHandler wraps the shared handler.
func NewPreflightHandler(h *handlers.Handler) *PreflightHandler {
	return &PreflightHandler{Handler: h}
}

// RegisterPreflightRoutes registers the endpoint. It connects with the
// credentials in the request, as Test does, so it takes an editor.
func (h *PreflightHandler) RegisterPreflightRoutes(mux *http.ServeMux) {
	mux.Handle("POST /api/sources/preflight", h.EditorOnly(h.Preflight))
}

// Preflight answers POST /api/sources/preflight with the source form's type,
// vhost and config: whether its database is ready for change capture, each
// failing line with the command that fixes it. 204 when change capture is
// off; nothing is changed on the database.
func (h *PreflightHandler) Preflight(w http.ResponseWriter, r *http.Request) {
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
	if !hermod.SourceUsesCDC(req.Config) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	report, err := h.check(r.Context(), storage.Source{Type: req.Type, VHost: req.VHost, Config: req.Config})
	switch {
	case errors.Is(err, preflight.ErrUnsupported):
		h.JsonError(w, err.Error(), http.StatusUnprocessableEntity)
		return
	case err != nil:
		h.JsonError(w, "Pre-flight failed: "+err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		preflight.Report
		Blocking bool `json:"blocking"`
	}{report, report.Blocking()})
}

func (h *PreflightHandler) check(ctx context.Context, src storage.Source) (preflight.Report, error) {
	if h.run != nil {
		return h.run(ctx, src)
	}
	if h.Registry == nil {
		return preflight.Report{}, errors.New("the engine registry is not available")
	}
	if src.Type != "postgres" && src.Type != "mysql" && src.Type != "mssql" {
		return preflight.Report{}, preflight.ErrUnsupported
	}
	connStr, driver, err := h.Registry.SourceConnString(ctx, src)
	if err != nil {
		return preflight.Report{}, err
	}
	db, err := sql.Open(driver, connStr)
	if err != nil {
		return preflight.Report{}, err
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	return preflight.Run(ctx, driver, db, preflight.Options{
		Slot:   src.Config["slot_name"],
		Tables: preflight.SplitTables(src.Config["tables"]),
	})
}
