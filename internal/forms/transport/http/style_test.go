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

// TestTheFormPageWearsTheSavedStyle: the builder's style settings reach the
// public page as CSS, so the form a person fills in looks like the one built.
func TestTheFormPageWearsTheSavedStyle(t *testing.T) {
	h, _ := handlerFor(map[string]string{
		"path":   "contact",
		"fields": `[{"name":"n","type":"text"}]`,
		"form_style": `{"theme":"dark","accent":"#7C3AED","text":"#F9FAFB","page":"#0B0F17","field":"#111827",
			"button_text":"#FFFFFF","font":"serif","size":"l","corners":"pill","spacing":"relaxed",
			"width":"wide","label_position":"left","header":"band","align":"center","title_weight":"regular","label_case":"upper"}`,
	})
	body := page(t, h, "contact")
	for _, want := range []string{
		"--accent:#7c3aed", "--text:#f9fafb", "--page:#0b0f17", "--field:#111827", "--button-text:#ffffff",
		"Georgia", "--size:18px", "--radius:999px", "--gap:28px", "--width:880px",
		`class="hf-theme-dark hf-labels-left hf-header-band hf-align-center hf-title-regular hf-labels-upper"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}

// TestAStyleValueCannotBreakOutOfTheStylesheet: a saved style is text an
// admin typed, or a request forged to the API. Anything not on the allow list
// is dropped for the default, so nothing reaches the page that could close
// the <style> element or pull in an outside resource.
func TestAStyleValueCannotBreakOutOfTheStylesheet(t *testing.T) {
	h, _ := handlerFor(map[string]string{
		"path":   "contact",
		"fields": `[{"name":"n","type":"text"}]`,
		"form_style": `{"accent":"red;}</style><script>alert(1)</script>","text":"url(https://evil.example/x)",
			"font":"x;background:url(//evil)","size":"xxl","theme":"\" onload=\"x","logo":"https://evil.example/logo.png"}`,
	})
	body := page(t, h, "contact")
	for _, bad := range []string{"<script>alert", "evil.example", "onload", "xxl"} {
		if strings.Contains(body, bad) {
			t.Errorf("the page carries %q", bad)
		}
	}
	if !strings.Contains(body, "--accent:#2563eb") {
		t.Error("a refused accent did not fall back to the default")
	}
}

// TestALogoIsAnInlineImage: the page's policy loads images only from itself or
// data: URLs, so the builder saves the logo inline, and only a raster image
// small enough to be a logo is drawn.
func TestALogoIsAnInlineImage(t *testing.T) {
	logo := "data:image/png;base64,iVBORw0KGgo="
	h, _ := handlerFor(map[string]string{"path": "contact", "fields": `[]`, "form_style": `{"logo":"` + logo + `"}`})
	if body := page(t, h, "contact"); !strings.Contains(body, `<img class="hf-logo" src="`+logo+`" alt="">`) {
		t.Error("the logo was not drawn")
	}
	big := "data:image/png;base64," + strings.Repeat("A", maxLogoBytes+4)
	h, _ = handlerFor(map[string]string{"path": "contact", "fields": `[]`, "form_style": `{"logo":"` + big + `"}`})
	if body := page(t, h, "contact"); strings.Contains(body, `<img class="hf-logo"`) {
		t.Error("an oversize logo was drawn")
	}
	h, _ = handlerFor(map[string]string{"path": "contact", "fields": `[]`, "form_style": `{"logo":"data:image/svg+xml;base64,PHN2Zz4="}`})
	if body := page(t, h, "contact"); strings.Contains(body, `<img class="hf-logo"`) {
		t.Error("an SVG logo, which can carry script, was drawn")
	}
}

// TestLayoutItemsAreDrawn: headings, paragraphs and separators placed in the
// builder were dropped from the public page, because it drew only fields
// with a name. The form's title is the h1, so a level 2 heading is an h3.
func TestLayoutItemsAreDrawn(t *testing.T) {
	h, _ := handlerFor(map[string]string{"path": "contact", "fields": `[
		{"type":"heading","content":"About <you>","level":2},
		{"type":"text_block","content":"Line one\nLine two"},
		{"type":"divider"},
		{"name":"first","type":"text","width":"half"}
	]`})
	body := page(t, h, "contact")
	for _, want := range []string{
		`<h3 class="hf-heading">About &lt;you&gt;</h3>`,
		`<p class="hf-text">Line one<br>Line two</p>`,
		`<hr class="hf-divider">`,
		`class="field col-6"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}
