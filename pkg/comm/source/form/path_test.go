// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package form

import "testing"

// TestAFormSourceReadsTheSamePathTheHandlerSavesTo: submissions are saved
// under /api/forms/<path>, and a source saved with a bare "contact" polled for
// "contact", so its submissions sat pending for ever.
func TestAFormSourceReadsTheSamePathTheHandlerSavesTo(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"contact", "/api/forms/contact"},
		{"/contact", "/api/forms/contact"},
		{"api/forms/contact", "/api/forms/contact"},
		{"/api/forms/contact", "/api/forms/contact"},
		{" /api/forms/a/b/ ", "/api/forms/a/b"},
		{"", "/api/forms/default"},
	} {
		in, want := c.in, c.want
		if got := CanonicalPath(in); got != want {
			t.Errorf("CanonicalPath(%q) = %q, want %q", in, got, want)
		}
	}
	s := NewFormSource("contact-path-test", nil)
	defer s.Close()
	if s.Path != "/api/forms/contact-path-test" {
		t.Errorf("a source saved as %q reads %q", "contact-path-test", s.Path)
	}
}
