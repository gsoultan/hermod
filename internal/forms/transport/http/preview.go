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
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"
)

const (
	maxPreviewBytes = 1 << 20
	maxPreviews     = 200
	previewTTL      = 15 * time.Minute
)

// previewVHostKey keeps a preview's vhost beside its form settings.
const previewVHostKey = "\x00vhost"

type preview struct {
	cfg     map[string]string
	created time.Time
}

// previewStore keeps the builder's unsaved forms long enough to draw them,
// bounded in count and age: previews are kept only in this process's memory.
type previewStore struct {
	mu    sync.Mutex
	items map[string]preview
	order []string
}

func newPreviewStore() *previewStore {
	return &previewStore{items: map[string]preview{}}
}

func (s *previewStore) put(cfg map[string]string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items[id] = preview{cfg: cfg, created: time.Now()}
	s.order = append(s.order, id)
	for len(s.order) > maxPreviews {
		delete(s.items, s.order[0])
		s.order = s.order[1:]
	}
	return id
}

func (s *previewStore) get(id string) (map[string]string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.items[id]
	if !ok || time.Since(p.created) > previewTTL {
		return nil, false
	}
	return p.cfg, true
}

// previewRequest is the builder's unsaved form.
type previewRequest struct {
	Fields          []json.RawMessage `json:"fields"`
	FormTitle       string            `json:"form_title"`
	FormDescription string            `json:"form_description"`
	FormStyle       json.RawMessage   `json:"form_style"`
	SubmitLabel     string            `json:"submit_label"`
	// VHost is the form's vhost: whose secrets and connections a field's
	// loaded choices use.
	VHost string `json:"vhost"`
}

// CreatePreview keeps an unsaved form for the builder to frame, and answers
// with the link that draws it.
func (h *FormHandler) CreatePreview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPreviewBytes)
	var req previewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		code := http.StatusBadRequest
		if _, tooBig := errors.AsType[*http.MaxBytesError](err); tooBig {
			code = http.StatusRequestEntityTooLarge
		}
		http.Error(w, "the preview could not be read", code)
		return
	}
	if !h.AllowConnectorVHost(w, r, req.VHost) {
		return
	}
	fields, _ := json.Marshal(req.Fields)
	cfg := map[string]string{
		"fields":           string(fields),
		"form_title":       req.FormTitle,
		"form_description": req.FormDescription,
		"form_style":       string(req.FormStyle),
		"submit_label":     req.SubmitLabel,
		previewVHostKey:    req.VHost,
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"url": "/forms/_preview/" + h.previews.put(cfg)})
}

// ServePreview draws a kept preview.
func (h *FormHandler) ServePreview(w http.ResponseWriter, r *http.Request) {
	cfg, ok := h.previews.get(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	h.renderPage(w, r, "preview", cfg[previewVHostKey], "/api/forms/_preview", cfg, true)
}
