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
	"strings"
	"testing"
)

const newTypeFields = `[
 {"name":"phone","label":"Phone","type":"phone"},
 {"name":"site","label":"Website","type":"url"},
 {"name":"stars","label":"Rating","type":"rating","max":5},
 {"name":"terms","label":"I agree to the terms","type":"consent","required":true},
 {"name":"campaign","label":"Campaign","type":"hidden","value":"spring"}
]`

// TestTheNewFieldTypesAreChecked: each new field type has its own rule on
// the server, which the page's inputs only hint at.
func TestTheNewFieldTypesAreChecked(t *testing.T) {
	for _, c := range []struct{ body, want string }{
		{`{"terms":true,"phone":"12"}`, "Phone: enter a phone number"},
		{`{"terms":true,"phone":"+1 555 <b>"}`, "Phone: enter a phone number"},
		{`{"terms":true,"site":"javascript:alert(1)"}`, "Website: enter a web address"},
		{`{"terms":true,"site":"example"}`, "Website: enter a web address"},
		{`{"terms":true,"stars":6}`, "Rating: choose from 1 to 5"},
		{`{"terms":true,"stars":2.5}`, "Rating: choose from 1 to 5"},
		{`{"terms":false}`, "I agree to the terms: this field is required"},
		{`{}`, "I agree to the terms: this field is required"},
	} {
		h, _ := guarded(map[string]string{"fields": newTypeFields})
		rec := postJSON(t, h, c.body)
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s answered %d %s, want %q", c.body, rec.Code, rec.Body.String(), c.want)
		}
	}
}

// TestTheNewFieldTypesAreStoredByType: a phone number keeps its leading +
// and zeros as text, a rating is a number, and consent is true.
func TestTheNewFieldTypesAreStoredByType(t *testing.T) {
	h, store := guarded(map[string]string{"fields": newTypeFields})
	rec := postJSON(t, h, `{"phone":"+62 0812-3456 7890","site":"https://example.com/a?b=c","stars":"4","terms":"on","campaign":"autumn"}`)
	if rec.Code != 202 {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	got := storedData(t, store)
	want := map[string]any{"phone": "+62 0812-3456 7890", "site": "https://example.com/a?b=c", "stars": float64(4), "terms": true, "campaign": "autumn"}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s stored as %#v, want %#v", k, got[k], w)
		}
	}
}

// TestTheNewFieldTypesAreDrawn: the page draws each type with the input a
// phone keyboard and a screen reader expect.
func TestTheNewFieldTypesAreDrawn(t *testing.T) {
	h, _ := handlerFor(map[string]string{"path": "contact", "fields": `[
		{"name":"phone","label":"Phone","type":"phone"},
		{"name":"site","label":"Website","type":"url"},
		{"name":"stars","label":"Rating","type":"rating","max":3,"required":true},
		{"name":"terms","label":"I agree <b>","type":"consent","required":true},
		{"name":"campaign","type":"hidden","value":"spring \"x\""},
		{"name":"topics","label":"Topics","type":"multiple","render":"checkbox","options":["A","B"]}
	]`})
	body := page(t, h, "contact")
	for _, want := range []string{
		`<input type="tel" id="phone" name="phone" autocomplete="tel" inputmode="tel" maxlength="20"`,
		`<input type="url" id="site" name="site" inputmode="url" maxlength="2048"`,
		`<fieldset class="hf-rating"><legend>Rating <span class="req">*</span></legend>`,
		`<input type="radio" id="stars-3" name="stars" value="3" required><label for="stars-3" title="3 of 3">★</label>`,
		`<label class="choice"><input type="checkbox" id="terms" name="terms" value="yes" required> I agree &lt;b&gt; <span class="req">*</span></label>`,
		`<input type="hidden" name="campaign" value="spring &quot;x&quot;">`,
		`<label class="choice"><input type="checkbox" name="topics" value="A"> A</label>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
}
