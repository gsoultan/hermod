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
	_ "embed"
	"net/http"
)

// formScriptPath is where the public page loads its script from. It is more
// specific than /forms/{path...}, so no form's path can take it.
const formScriptPath = "/forms/_hermod/form.js"

//go:embed assets/form.js
var formScript []byte

// serveFormScript serves the script every public form page loads: rules that
// show and hide fields, page steps, and character counts.
func serveFormScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(formScript)
}
