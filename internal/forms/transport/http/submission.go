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
	"net/url"
	"strings"
)

// DefaultMaxSubmissionMB caps a submission, files included, when the form
// sets no limit of its own.
const DefaultMaxSubmissionMB = 10

// maxPostedKeys bounds how many keys a submission may carry, so a body within
// the size limit still cannot be a million tiny fields.
const maxPostedKeys = 1000

var errTooLarge = errors.New("this submission is larger than the form accepts")

// readSubmission reads a JSON, urlencoded or multipart body, never more than
// maxBytes of it.
func readSubmission(w http.ResponseWriter, r *http.Request, maxBytes int64) (map[string]any, int, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	payload := make(map[string]any)
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		// UseNumber keeps a number's digits as sent: decoding into float64
		// rounded 9007199254740993 to ...992 before any check saw it.
		dec := json.NewDecoder(r.Body)
		dec.UseNumber()
		if err := dec.Decode(&payload); err != nil {
			if tooLarge(err) {
				return nil, http.StatusRequestEntityTooLarge, errTooLarge
			}
			return nil, http.StatusBadRequest, errors.New("the submission is not valid JSON")
		}
	} else {
		// Files past 8 MB are spooled to disk rather than held in memory.
		err := r.ParseMultipartForm(min(maxBytes, 8<<20)) //nolint:gosec // G120: r.Body is capped by MaxBytesReader above.
		if errors.Is(err, http.ErrNotMultipart) {
			err = r.ParseForm()
		}
		if err != nil {
			if tooLarge(err) {
				return nil, http.StatusRequestEntityTooLarge, errTooLarge
			}
			return nil, http.StatusBadRequest, errors.New("the form could not be read")
		}
		for k, v := range r.PostForm {
			payload[k] = formValue(v)
		}
	}
	if len(payload) > maxPostedKeys {
		return nil, http.StatusRequestEntityTooLarge, errTooLarge
	}
	return payload, 0, nil
}

func tooLarge(err error) bool {
	var mbe *http.MaxBytesError
	return errors.As(err, &mbe) || strings.Contains(err.Error(), "request body too large")
}

// paramKeys is the comma-separated list of query parameters a form keeps.
func paramKeys(list string) []string {
	var keys []string
	for k := range strings.SplitSeq(list, ",") {
		if k = strings.TrimSpace(k); k != "" {
			keys = append(keys, k)
		}
	}
	return keys
}

// mergeExtraParams adds the form's fixed parameters to the answers. A visitor's
// own answer keeps its key: a fixed parameter never overwrites it.
func mergeExtraParams(answers map[string]any, extra string) {
	if strings.TrimSpace(extra) == "" {
		return
	}
	var params map[string]any
	dec := json.NewDecoder(strings.NewReader(extra))
	dec.UseNumber()
	if dec.Decode(&params) != nil {
		return
	}
	for k, v := range params {
		if _, taken := answers[k]; !taken {
			answers[k] = v
		}
	}
}

// turnstileOrigin serves the Turnstile captcha's script and frame.
const turnstileOrigin = "https://challenges.cloudflare.com"

// setPageSecurityHeaders: a page Hermod serves to the public runs only
// Hermod's own form script (never inline script), loads nothing from elsewhere, and posts only back to Hermod. Escaping keeps
// configured text from becoming markup; this keeps markup that slipped through
// from doing anything. The one exception is the captcha, when the form uses
// one: its script and frame, from its own origin and nowhere else.
// ancestors is who may frame the page (frameAncestors): never X-Frame-Options,
// which cannot name another website.
func setPageSecurityHeaders(w http.ResponseWriter, captcha bool, ancestors string) {
	csp := "default-src 'none'; style-src 'unsafe-inline'; img-src 'self' data:; form-action 'self'; base-uri 'none'; script-src 'self'; frame-ancestors " + ancestors
	if captcha {
		csp = strings.Replace(csp, "script-src 'self'", "script-src "+turnstileOrigin+" 'self'", 1)
		csp += "; frame-src " + turnstileOrigin + "; connect-src " + turnstileOrigin
	}
	h := w.Header()
	h.Set("Content-Security-Policy", csp)
	// A website the owner listed frames this page; the app-wide DENY would
	// draw it as a refused, blank frame. frame-ancestors decides instead, and
	// when it names only Hermod a browser too old to read it is told the same.
	h.Del("X-Frame-Options")
	if ancestors == "'self'" {
		h.Set("X-Frame-Options", "SAMEORIGIN")
	}
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
}

// safeRedirect reports whether a saved redirect address may be sent to the
// browser: an absolute http(s) URL with a host, or a path on this site. A
// "javascript:" or "data:" URL, or a protocol-relative "//host" (which a
// browser also reads from "/\host"), is refused.
func safeRedirect(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "\\\r\n") {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	if u.Scheme == "" && u.Host == "" {
		return raw, strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//")
	}
	return raw, (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
