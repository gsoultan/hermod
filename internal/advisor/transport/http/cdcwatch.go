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
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gsoultan/hermod/internal/advisor/cdcwatch"
	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/storage"
)

// CDCWatchHandler serves what the change capture watcher found: the list
// Home and Connections read, a check on demand for a source's Diagnosis
// tab, and the watcher's settings.
type CDCWatchHandler struct {
	*handlers.Handler
	watcher *cdcwatch.Watcher
}

func NewCDCWatchHandler(h *handlers.Handler, w *cdcwatch.Watcher) *CDCWatchHandler {
	return &CDCWatchHandler{Handler: h, watcher: w}
}

func (h *CDCWatchHandler) RegisterCDCWatchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/cdc-watch", h.List)
	mux.Handle("POST /api/sources/{id}/cdc-check", h.EditorOnly(h.Check))
	mux.Handle("GET /api/cdc-watch/settings", h.AdminOnly(h.GetSettings))
	mux.Handle("PUT /api/cdc-watch/settings", h.AdminOnly(h.SaveSettings))
}

func (h *CDCWatchHandler) visible(r *http.Request) func(vhost string) bool {
	return func(vhost string) bool { return h.MayUseVHost(r, vhost) }
}

// List is the latest check of every database whose sources the caller may
// see. It reads what the watcher already holds and connects to nothing.
func (h *CDCWatchHandler) List(w http.ResponseWriter, r *http.Request) {
	entries := []cdcwatch.Entry{}
	if h.watcher != nil {
		if got := h.watcher.Latest(h.visible(r)); got != nil {
			entries = got
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(entries)
}

// Check connects to the source's database now. It only reads.
func (h *CDCWatchHandler) Check(w http.ResponseWriter, r *http.Request) {
	src, err := h.Storage.GetSource(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			h.JsonError(w, "Source not found", http.StatusNotFound)
		} else {
			h.JsonError(w, "Failed to load source", http.StatusInternalServerError)
		}
		return
	}
	if !h.MayUseVHost(r, src.VHost) {
		h.JsonError(w, "Forbidden: you do not have access to this source's vhost", http.StatusForbidden)
		return
	}
	if h.watcher == nil {
		h.JsonError(w, "The change capture watcher is not running", http.StatusServiceUnavailable)
		return
	}
	entry, err := h.watcher.CheckSource(r.Context(), src)
	switch {
	case errors.Is(err, cdcwatch.ErrUnsupported):
		h.JsonError(w, err.Error(), http.StatusUnprocessableEntity)
		return
	case err != nil:
		// The database is the one not answering; the error names what
		// failed, never the connection string.
		h.JsonError(w, err.Error(), http.StatusBadGateway)
		return
	}
	h.RecordAuditLog(r, "INFO", "Checked change capture on a source database", "SOURCE_CDC_CHECK", "", src.ID, "", nil)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(entry)
}

func (h *CDCWatchHandler) GetSettings(w http.ResponseWriter, r *http.Request) {
	s := cdcwatch.LoadSettings(r.Context(), h.Storage).Filled()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s)
}

func (h *CDCWatchHandler) SaveSettings(w http.ResponseWriter, r *http.Request) {
	var s cdcwatch.Settings
	if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
		h.JsonError(w, "Settings must be JSON", http.StatusBadRequest)
		return
	}
	if s.StaleMinutes < 0 || s.WarnGB < 0 || s.IntervalMinutes < 0 {
		h.JsonError(w, "Durations and sizes cannot be negative", http.StatusBadRequest)
		return
	}
	raw, err := json.Marshal(s)
	if err != nil {
		h.JsonError(w, "Failed to save settings", http.StatusInternalServerError)
		return
	}
	if err := h.Storage.SaveSetting(r.Context(), cdcwatch.SettingsKey, string(raw)); err != nil {
		h.JsonError(w, "Failed to save settings", http.StatusInternalServerError)
		return
	}
	h.RecordAuditLog(r, "INFO", "Changed change capture warning settings", "CDC_WATCH_SETTINGS", "", "", "", nil)
	w.WriteHeader(http.StatusNoContent)
}
