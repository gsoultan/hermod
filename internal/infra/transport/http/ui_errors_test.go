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
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"golang.org/x/time/rate"
)

// recordingWarner keeps what was logged, so a test can read the line back.
type recordingWarner struct {
	mu    sync.Mutex
	lines []map[string]any
}

func (w *recordingWarner) Warn(msg string, kv ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	line := map[string]any{"msg": msg}
	for i := 0; i+1 < len(kv); i += 2 {
		line[fmt.Sprint(kv[i])] = kv[i+1]
	}
	w.lines = append(w.lines, line)
}

func postUIError(t *testing.T, sink *uiErrorSink, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/ui-errors", strings.NewReader(body))
	rec := httptest.NewRecorder()
	sink.serve(rec, req, "alice")
	return rec
}

func newTestSink(log *recordingWarner, perSecond rate.Limit, burst int) *uiErrorSink {
	return &uiErrorSink{log: log, limiter: rate.NewLimiter(perSecond, burst)}
}

// A crash in the browser used to be seen by nobody but the person in front of
// it: nothing recorded uncaught errors, so the first anyone heard of one was a
// report from a user. The UI now posts them here, and they land in the
// server's log and in hermod_ui_errors_total.
func TestAUIErrorIsLoggedAndCounted(t *testing.T) {
	log := &recordingWarner{}
	sink := newTestSink(log, rate.Inf, 1)
	before := testutil.ToFloat64(uiErrorsTotal.WithLabelValues("uncaught"))

	rec := postUIError(t, sink, `{"kind":"uncaught","message":"x is undefined","stack":"at Foo","component_stack":"in Foo","path":"/workflows/7","build":"abc"}`)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status %d, want 204", rec.Code)
	}
	if len(log.lines) != 1 {
		t.Fatalf("%d log lines, want 1", len(log.lines))
	}
	line := log.lines[0]
	for key, want := range map[string]string{
		"kind": "uncaught", "message": "x is undefined", "stack": "at Foo",
		"component_stack": "in Foo", "path": "/workflows/7", "build": "abc", "user": "alice",
	} {
		if got := fmt.Sprint(line[key]); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if after := testutil.ToFloat64(uiErrorsTotal.WithLabelValues("uncaught")); after != before+1 {
		t.Errorf("hermod_ui_errors_total{kind=uncaught} went %v -> %v, want +1", before, after)
	}
}

// The body is written by a browser, so by anyone holding a session. The
// counter's label must stay a short fixed set, and a log line must not be
// able to forge another one.
func TestAUIErrorReportIsBoundedAndSanitised(t *testing.T) {
	log := &recordingWarner{}
	sink := newTestSink(log, rate.Inf, 1)

	long := strings.Repeat("a", 5000)
	body := fmt.Sprintf(`{"kind":"made-up","message":"one\u0007two\r\nfake=line %s","stack":"%s","path":"/x?token=secret#frag"}`, long, strings.Repeat("s", 20000))
	if rec := postUIError(t, sink, body); rec.Code != http.StatusNoContent {
		t.Fatalf("status %d, want 204", rec.Code)
	}
	line := log.lines[0]

	if got := line["kind"]; got != "other" {
		t.Errorf("an unknown kind was logged as %q; only known kinds may become a metric label", got)
	}
	msg := fmt.Sprint(line["message"])
	if strings.ContainsAny(msg, "\a\r\n") {
		t.Errorf("control characters reached the log: %q", msg)
	}
	if len(msg) > uiErrorMaxMessage {
		t.Errorf("message is %d bytes, want at most %d", len(msg), uiErrorMaxMessage)
	}
	if n := len(fmt.Sprint(line["stack"])); n > uiErrorMaxStack {
		t.Errorf("stack is %d bytes, want at most %d", n, uiErrorMaxStack)
	}
	if got := line["path"]; got != "/x" {
		t.Errorf("path = %q: the query string and fragment can carry tokens and must not be logged", got)
	}
}

func TestAUIErrorReportIsRefusedWhenMalformedOrTooLarge(t *testing.T) {
	log := &recordingWarner{}
	sink := newTestSink(log, rate.Inf, 1)

	if rec := postUIError(t, sink, `{not json`); rec.Code != http.StatusBadRequest {
		t.Errorf("malformed body: status %d, want 400", rec.Code)
	}
	huge := `{"message":"` + strings.Repeat("a", uiErrorMaxBody) + `"}`
	if rec := postUIError(t, sink, huge); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized body: status %d, want 413", rec.Code)
	}
	if len(log.lines) != 0 {
		t.Errorf("a refused report was logged: %v", log.lines)
	}
}

// A page stuck in an error loop reports on every render. That must cost a
// bounded number of log lines, not fill the disk.
func TestUIErrorReportsAreRateLimited(t *testing.T) {
	log := &recordingWarner{}
	sink := newTestSink(log, 0, 3)

	codes := make([]int, 5)
	for i := range codes {
		codes[i] = postUIError(t, sink, `{"kind":"caught","message":"loop"}`).Code
	}
	want := []int{204, 204, 204, 429, 429}
	for i := range want {
		if codes[i] != want[i] {
			t.Fatalf("responses %v, want %v", codes, want)
		}
	}
	if len(log.lines) != 3 {
		t.Errorf("%d lines logged, want 3", len(log.lines))
	}
}
