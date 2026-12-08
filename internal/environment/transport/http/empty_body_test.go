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
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/gsoultan/hermod/internal/environment"
)

// callChunked posts with no body and no Content-Length, the way a request
// reaches Hermod through a proxy that forwards an empty body chunked: the
// server sees ContentLength -1, not 0.
func (in *instance) callChunked(t *testing.T, as, method, path string) (int, string) {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), method, in.srv.URL+path, http.NoBody)
	req.TransferEncoding = []string{"chunked"}
	req.Header.Set("X-Test-As", as)
	res, err := in.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(out)
}

// Approving a release used to answer 400 "EOF" when the request carried no
// body but no Content-Length of 0 either: the handler only skipped decoding
// for ContentLength == 0, so the empty chunked body was decoded and the JSON
// decoder's io.EOF went to the person as the whole error.
func TestDecidingWithAnEmptyBodyOfUnknownLengthIsNotAnEOF(t *testing.T) {
	t.Run("approve here", func(t *testing.T) {
		stg, prd, link := linked(t)
		var sent environment.Promotion
		stg.must(t, http.StatusCreated, "editor", http.MethodPost, "/api/environments/links/"+link.ID+"/promotions",
			map[string]any{"workflow_id": "wf-orders"}, &sent)
		code, body := prd.callChunked(t, "admin", http.MethodPost, "/api/environments/promotions/"+sent.ID+"/approve")
		if code != http.StatusOK || strings.Contains(body, "EOF") {
			t.Fatalf("approve = %d %s", code, body)
		}
	})
	t.Run("approve from the sender", func(t *testing.T) {
		stg, prd, link := linked(t)
		var sent environment.Promotion
		stg.must(t, http.StatusCreated, "editor", http.MethodPost, "/api/environments/links/"+link.ID+"/promotions",
			map[string]any{"workflow_id": "wf-orders"}, &sent)
		var peers []struct {
			ID string `json:"id"`
		}
		prd.must(t, http.StatusOK, "admin", http.MethodGet, "/api/environments/peers", nil, &peers)
		prd.must(t, http.StatusNoContent, "admin", http.MethodPatch, "/api/environments/peers/"+peers[0].ID, map[string]bool{"decide": true}, nil)
		code, body := stg.callChunked(t, "admin", http.MethodPost, "/api/environments/sent/"+sent.ID+"/approve")
		if code != http.StatusOK || strings.Contains(body, "EOF") {
			t.Fatalf("approve sent = %d %s", code, body)
		}
	})
	t.Run("reject here", func(t *testing.T) {
		stg, prd, link := linked(t)
		var sent environment.Promotion
		stg.must(t, http.StatusCreated, "editor", http.MethodPost, "/api/environments/links/"+link.ID+"/promotions",
			map[string]any{"workflow_id": "wf-orders"}, &sent)
		code, body := prd.callChunked(t, "admin", http.MethodPost, "/api/environments/promotions/"+sent.ID+"/reject")
		if code != http.StatusOK || strings.Contains(body, "EOF") {
			t.Fatalf("reject = %d %s", code, body)
		}
	})
}
