// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package browser

import "testing"

func TestHosts_Allows(t *testing.T) {
	h, err := ParseHosts([]string{"erp.example.com", " *.Vendor.io ", "odoo.local:8069", "10.0.0.5", ""})
	if err != nil {
		t.Fatal(err)
	}
	for raw, want := range map[string]bool{
		"https://erp.example.com/a?b":      true,
		"http://ERP.example.com:8080/":     true,
		"https://erp.example.com./":        true,
		"wss://erp.example.com/live":       true,
		"https://app.vendor.io/":           true,
		"https://a.b.vendor.io/":           true,
		"https://vendor.io/":               false,
		"https://evilvendor.io/":           false,
		"https://erp.example.com.evil.io/": false,
		"https://evil.io/erp.example.com":  false,
		"https://erp.example.com@evil.io/": false,
		"http://odoo.local:8069/web":       true,
		"http://odoo.local/":               false,
		"http://10.0.0.5:81/":              true,
		"http://169.254.169.254/latest":    false,
		"data:text/plain,x":                true,
		"file:///etc/passwd":               false,
		"chrome://settings":                false,
		"javascript:alert(1)":              false,
		"":                                 false,
	} {
		if got := h.AllowsURL(raw); got != want {
			t.Errorf("AllowsURL(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestParseHosts_Refuses(t *testing.T) {
	for _, bad := range [][]string{nil, {""}, {"*"}, {"*.com"}, {"https://erp.example.com"}, {"erp.example.com/path"}, {"a b"}, {"erp:"}, {"ev*il.com"}, {"user@erp.com"}} {
		if h, err := ParseHosts(bad); err == nil {
			t.Errorf("ParseHosts(%q) = %v, want an error", bad, h)
		}
	}
}
