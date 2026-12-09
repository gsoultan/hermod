// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".


package api

import (
	"path"
	"strings"
)

// staticFileExtensions are the kinds of file the UI build serves. A request
// for one of them names a file, never a client-side route.
var staticFileExtensions = map[string]bool{
	".js": true, ".mjs": true, ".css": true, ".map": true, ".json": true,
	".br": true, ".gz": true, ".wasm": true, ".html": true, ".webmanifest": true,
	".svg": true, ".png": true, ".jpg": true, ".jpeg": true, ".webp": true,
	".ico": true, ".gif": true, ".woff": true, ".woff2": true, ".ttf": true,
	".txt": true,
}

// servesIndexForMissingPath reports whether a path the static files do not
// hold should get index.html, so the client router can draw it. Only routes
// do. A missing file gets a 404: a tab opened before an update asks for
// chunks the update removed, and index.html in their place reaches the
// browser as a script that fails with a MIME error, which the app cannot
// tell apart from a bug. A 404 is a failed import, which the app recovers
// from by reloading into the new build.
func servesIndexForMissingPath(p string) bool {
	p = strings.TrimPrefix(p, "/")
	if strings.HasPrefix(p, "assets/") {
		return false
	}
	return !staticFileExtensions[strings.ToLower(path.Ext(p))]
}
