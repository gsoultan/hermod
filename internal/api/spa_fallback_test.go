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

import "testing"

// A tab opened before an update still asks for the old build's chunks, and
// the update deleted them. The SPA fallback used to answer every missing path
// with index.html and a 200, so the browser got HTML where it expected a
// script, failed with a MIME error, and the page broke with no way for the app
// to tell what happened. A missing file must be a 404; only a missing route
// gets index.html.
func TestServesIndexForMissingPath(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{"", true},
		{"workflows", true},
		{"workflows/79cff8e0-8393-41a8-a288-39ed47d8fe96", true},
		{"workflows/79cff8e0-8393-41a8-a288-39ed47d8fe96/edit", true},
		{"settings/profile", true},

		{"assets/TracesTab-DTIHvBvl.js", false},
		{"assets/index-CAj72fme.css", false},
		{"assets/index-CAj72fme.js.br", false},
		{"assets/anything", false},
		{"sw.js", false},
		{"workbox-5d1e2f3a.js", false},
		{"build.json", false},
		{"favicon.svg", false},
		{"pwa-192.png", false},
		{"fonts/inter.woff2", false},
	}
	for _, tt := range tests {
		if got := servesIndexForMissingPath(tt.path); got != tt.want {
			t.Errorf("servesIndexForMissingPath(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}
