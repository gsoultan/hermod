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
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"golang.org/x/time/rate"
)

// Bounds on a report. The body is written by a browser, so by anyone with a
// session: each field is cut to a size that still holds a useful stack.
const (
	uiErrorMaxBody    = 32 << 10
	uiErrorMaxMessage = 1 << 10
	uiErrorMaxStack   = 8 << 10
	uiErrorMaxShort   = 256
)

// uiErrorKinds are where in the UI an error was caught. Anything else is
// logged as "other", so the metric's label set stays fixed.
var uiErrorKinds = map[string]bool{
	"uncaught":    true, // React root: no error boundary caught it
	"caught":      true, // React root: an error boundary caught it
	"recoverable": true, // React root: React recovered on its own
	"window":      true, // window 'error' event, outside React
	"rejection":   true, // unhandled promise rejection
}

var uiErrorsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "hermod_ui_errors_total",
	Help: "Errors the browser UI reported, by where they were caught. Any rise " +
		"after a release points at a UI regression; the server log has each stack.",
}, []string{"kind"})

// uiErrorReport is one error as the UI sends it (ui/src/lib/errorReporter.ts).
type uiErrorReport struct {
	Kind           string `json:"kind"`
	Message        string `json:"message"`
	Stack          string `json:"stack"`
	ComponentStack string `json:"component_stack"`
	Path           string `json:"path"`
	Build          string `json:"build"`
}

// warner is the one logging call a sink makes. hermod.Logger and *slog.Logger
// both satisfy it.
type warner interface {
	Warn(msg string, keysAndValues ...any)
}

// uiErrorSink records UI error reports: a log line with the stack and a
// counter by kind. Process-wide rate limited, because a page caught in an
// error loop reports on every render.
type uiErrorSink struct {
	log     warner
	limiter *rate.Limiter
}

// defaultUIErrorLimiter allows a burst of 20 reports, then one a second, for
// the whole process.
var defaultUIErrorLimiter = rate.NewLimiter(rate.Every(time.Second), 20)

// ReportUIError records an error the browser UI could not handle. Any
// signed-in role may report its own browser's errors; nothing is stored but a
// log line and a counter.
func (h *InfraHandler) ReportUIError(w http.ResponseWriter, r *http.Request) {
	sink := &uiErrorSink{log: h.uiErrorLogger(), limiter: defaultUIErrorLimiter}
	sink.serve(w, r, requestUsername(r))
}

func (h *InfraHandler) uiErrorLogger() warner {
	if h.Handler != nil && h.Registry != nil {
		if l := h.Registry.GetLogger(); l != nil {
			return l
		}
	}
	return slog.Default()
}

func requestUsername(r *http.Request) string {
	if u, ok := r.Context().Value(handlers.UserContextKey).(*storage.User); ok && u != nil {
		return u.Username
	}
	return ""
}

func (s *uiErrorSink) serve(w http.ResponseWriter, r *http.Request, user string) {
	var rep uiErrorReport
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, uiErrorMaxBody)).Decode(&rep)
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		http.Error(w, "report too large", http.StatusRequestEntityTooLarge)
		return
	case err != nil:
		http.Error(w, "invalid report", http.StatusBadRequest)
		return
	}
	if !s.limiter.Allow() {
		http.Error(w, "too many reports", http.StatusTooManyRequests)
		return
	}
	s.record(rep, user)
	w.WriteHeader(http.StatusNoContent)
}

func (s *uiErrorSink) record(rep uiErrorReport, user string) {
	kind := rep.Kind
	if !uiErrorKinds[kind] {
		kind = "other"
	}
	uiErrorsTotal.WithLabelValues(kind).Inc()
	s.log.Warn("UI error",
		"kind", kind,
		"message", oneLine(rep.Message, uiErrorMaxMessage),
		"stack", multiLine(rep.Stack, uiErrorMaxStack),
		"component_stack", multiLine(rep.ComponentStack, uiErrorMaxStack),
		"path", oneLine(pathOnly(rep.Path), uiErrorMaxShort),
		"build", oneLine(rep.Build, uiErrorMaxShort),
		"user", user,
	)
}

// pathOnly drops the query string and fragment, which can carry tokens.
func pathOnly(p string) string {
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		return p[:i]
	}
	return p
}

// oneLine keeps printable characters only, so a value cannot start a forged
// log line, and cuts it to limit bytes on a character boundary.
func oneLine(s string, limit int) string {
	return clean(s, limit, false)
}

// multiLine is oneLine that keeps line breaks and tabs, for stacks.
func multiLine(s string, limit int) string {
	return clean(s, limit, true)
}

func clean(s string, limit int, keepLines bool) string {
	var b strings.Builder
	for _, r := range strings.ToValidUTF8(s, "") {
		if !keptRune(r, keepLines) {
			r = ' '
		}
		if b.Len()+len(string(r)) > limit {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

func keptRune(r rune, keepLines bool) bool {
	return unicode.IsPrint(r) || (keepLines && (r == '\n' || r == '\t'))
}
