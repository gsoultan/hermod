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
	"cmp"
	"crypto/sha512"
	_ "embed"
	"encoding/base64"
	"net/http"
	"regexp"
	"strings"
)

// embedScriptPath is the loader a website includes to show a form. Like
// formScriptPath it is more specific than /forms/{path...}, so no form's path
// can take it.
const embedScriptPath = "/forms/_hermod/embed.js"

//go:embed assets/embed.js
var embedScript []byte

// embedScriptIntegrity is the value a snippet pins the loader with. The file
// is the same for every form, so one hash serves them all.
var embedScriptIntegrity = func() string {
	sum := sha512.Sum384(embedScript)
	return "sha384-" + base64.StdEncoding.EncodeToString(sum[:])
}()

// maxEmbedOrigins bounds the list, and with it the policy header it becomes.
const maxEmbedOrigins = 50

// embedOrigin is a website that may frame a form, exactly as frame-ancestors
// reads one: https, a host (optionally every subdomain of one), an optional
// port, and nothing else. Its character set holds no space, quote, ";" or
// line break, so an entry can never end the directive and start another.
// Plain http is accepted only for a site on this machine, for testing: any
// other http site can be impersonated on the network it is reached over.
var embedOrigin = regexp.MustCompile(`^(?:https://(?:\*\.)?[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+|http://(?:localhost|127\.0\.0\.1))(?::(?:[1-9][0-9]{0,3}|[1-5][0-9]{4}|6[0-4][0-9]{3}|65[0-4][0-9]{2}|655[0-2][0-9]|6553[0-5]))?$`)

// embedOrigins is the form's list of websites, as saved, with every entry that
// is not a plain origin dropped. Entries may be separated by commas, spaces or
// lines.
func embedOrigins(raw string) []string {
	var out []string
	for _, o := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\n' || r == '\r' || r == '\t'
	}) {
		o = strings.TrimSuffix(strings.ToLower(o), "/")
		if embedOrigin.MatchString(o) && len(out) < maxEmbedOrigins {
			out = append(out, o)
		}
	}
	return out
}

// frameAncestors is who may show a form's pages in a frame: Hermod itself,
// and, when the owner turned embedding on, the websites they listed.
func frameAncestors(cfg map[string]string) string {
	sources := []string{"'self'"}
	if cfg["embed"] == "true" {
		sources = append(sources, embedOrigins(cfg["embed_origins"])...)
	}
	return strings.Join(sources, " ")
}

// serveEmbedScript serves the loader. A website pins it with an integrity
// hash, which a browser checks on a script from another site only when the
// script is served for CORS: so it is, to everyone, and without credentials.
func serveEmbedScript(w http.ResponseWriter, _ *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=300")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Access-Control-Allow-Origin", "*")
	h.Del("Access-Control-Allow-Credentials")
	_, _ = w.Write(embedScript)
}

// embedded reports whether a post came from a form shown on another website.
func embedded(payload map[string]any) bool {
	v, _ := payload["hf_embed"].(string)
	return v == "1"
}

// writeEmbeddedDone answers an embedded post. A redirect would move only the
// frame and leave the page around it none the wiser; this page instead hands
// the form script the checked address and where to open it, and the script
// tells the embedding page the form was sent.
func (h *FormHandler) writeEmbeddedDone(w http.ResponseWriter, cfg map[string]string) {
	redirect, ok := safeRedirect(cfg["redirect_url"])
	if !ok {
		redirect = ""
	}
	target := "page"
	if cfg["embed_redirect"] == "frame" {
		target = "frame"
	}
	setPageSecurityHeaders(w, false, frameAncestors(cfg))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	msg := h.HtmlEscape(cmp.Or(cfg["success_message"], "Your submission has been received."))
	var sb strings.Builder
	sb.WriteString("<!DOCTYPE html><meta charset=\"utf-8\"><title>Thank you</title>")
	sb.WriteString("<div data-hermod-done data-redirect=\"" + h.HtmlEscape(redirect) + "\" data-target=\"" + target + "\">")
	sb.WriteString("<h1>Thank you!</h1><p>" + msg + "</p></div>")
	sb.WriteString("<script src=\"" + formScriptPath + "\" defer></script>")
	_, _ = w.Write([]byte(sb.String())) //nolint:gosec // G705: every configured value is HTML-escaped, and the page runs only Hermod's own script.
}
