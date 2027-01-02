// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package worker

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gsoultan/hermod/internal/aiconnection"
)

// A worker has no database, so the control plane tells it its vhosts' AI
// connections and data residency rule. Its storage has to be an
// aiconnection.Remote, or a worker would know of no rule at all.
func TestWorkerStorageReadsAISettingsThroughTheAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Worker-Token") != "worker-token" || r.Method != http.MethodGet {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		if r.URL.EscapedPath() != "/api/worker/vhosts/a%2Fb/ai/settings" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"residency":{"restricted":true,"regions":["eu-*"]},"connections":[{"name":"main","provider":"ollama","api_key":"{{secret.K}}"}]}`))
	}))
	defer srv.Close()

	remote, ok := NewAPIStorage(NewWorkerAPIClient(srv.URL, "worker-token")).(aiconnection.Remote)
	if !ok {
		t.Fatal("the worker's API storage does not implement aiconnection.Remote")
	}
	s, err := remote.AISettings(t.Context(), "a/b")
	if err != nil {
		t.Fatal(err)
	}
	if c, ok := s.Find("main"); !ok || c.APIKey != "{{secret.K}}" || !s.Residency.Restricted {
		t.Fatalf("settings = %+v", s)
	}
	// A control plane that does not answer is no permission.
	if _, err := remote.AISettings(t.Context(), "other"); err == nil {
		t.Fatal("a 404 was read as no rule")
	}
}
