// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package httpclient

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSentButUnanswered(t *testing.T) {
	// Nothing listens: the dial fails, so the request never left.
	l, _ := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	_ = l.Close()
	err := get(t, http.DefaultClient, "http://"+addr)
	if err == nil || SentButUnanswered(err) {
		t.Errorf("a refused dial counts as sent: %v", err)
	}

	// The server takes the request and never answers in time.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
	}))
	defer srv.Close()
	c := &http.Client{Timeout: 20 * time.Millisecond}
	err = get(t, c, srv.URL)
	if err == nil || !SentButUnanswered(err) {
		t.Errorf("a request the server took and did not answer counts as not sent: %v", err)
	}
	if SentButUnanswered(nil) || SentButUnanswered(errors.New("api: chat not found")) {
		t.Error("no error, or an answer, counts as sent and unanswered")
	}
}

// get is c's GET of target, its body closed.
func get(t *testing.T, c *http.Client, target string) error {
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	resp, err := c.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
	return err
}
