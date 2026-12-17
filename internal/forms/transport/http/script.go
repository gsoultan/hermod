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
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"net/http"
	"strings"
)

// formScriptPath is where the public page loads its script from. It is more
// specific than /forms/{path...}, so no form's path can take it.
const formScriptPath = "/forms/_hermod/form.js"

//go:embed assets/form.js
var formScript []byte

// formScriptHash is the CSP source that allows formScript when a page carries
// it inline, as the builder's preview does.
var formScriptHash = func() string {
	sum := sha256.Sum256(formScript)
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}()

// writeFormScript ends a form page with its script. The public page loads it
// by URL, which browsers cache. The builder's preview carries it inline: the
// builder frames the preview in a sandbox without allow-same-origin, and
// Safari matches CSP 'self' against that opaque origin, which matches nothing,
// so it refused the script by URL and the preview ran without it.
func writeFormScript(sb *strings.Builder, preview bool) {
	if preview {
		sb.WriteString("<script>" + string(formScript) + "</script>")
		return
	}
	sb.WriteString("<script src=\"" + formScriptPath + "\" defer></script>")
}

// allowInlineFormScript lets a page that carries formScript inline run it,
// and nothing else inline: the script is allowed by its hash, not by origin.
func allowInlineFormScript(w http.ResponseWriter) {
	csp := w.Header().Get("Content-Security-Policy")
	w.Header().Set("Content-Security-Policy", strings.Replace(csp, "script-src 'self'", "script-src "+formScriptHash, 1))
}

// serveFormScript serves the script every public form page loads: rules that
// show and hide fields, page steps, and character counts.
func serveFormScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(formScript)
}
