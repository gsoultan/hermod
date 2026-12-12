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
	"encoding/base64"
	"net/url"
	"strings"
	"testing"
)

const orderFields = `[
 {"name":"items","label":"Line items","type":"table","required":true,"max_rows":3,"table":{"columns":[
   {"key":"product","label":"Product","type":"one","options":["Widget","Gadget"]},
   {"key":"qty","label":"Qty","type":"number"},
   {"key":"price","label":"Price","type":"number"}]}},
 {"name":"shipping","label":"Shipping","type":"number"},
 {"name":"total","label":"Total","type":"calculated","formula":"sum(items.qty * items.price) + shipping","decimals":2}
]`

// TestARepeatingGroupArrivesAsTypedRows: the page posts a row's cells as
// items.0.qty and so on. They arrive as one list of rows, each cell checked
// and stored by its column's type, and rows left empty are dropped.
func TestARepeatingGroupArrivesAsTypedRows(t *testing.T) {
	h, store := guarded(map[string]string{"fields": orderFields})
	form := url.Values{
		"items.0.product": {"Widget"}, "items.0.qty": {"2"}, "items.0.price": {"9.50"},
		"items.1.product": {""}, "items.1.qty": {""}, "items.1.price": {""},
		"items.2.product": {"Gadget"}, "items.2.qty": {"1"}, "items.2.price": {"20"},
		"shipping": {"5"}, "total": {"0.01"},
	}
	rec := browserPost(t, h, form)
	if rec.Code != 202 {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	got := storedData(t, store)
	rows, _ := got["items"].([]any)
	if len(rows) != 2 {
		t.Fatalf("stored rows %#v", got["items"])
	}
	first := rows[0].(map[string]any)
	if first["product"] != "Widget" || first["qty"] != float64(2) || first["price"] != 9.5 {
		t.Errorf("first row stored as %#v", first)
	}
	for k := range got {
		if strings.HasPrefix(k, "items.") {
			t.Errorf("the flat key %q was stored", k)
		}
	}
	// The total is the server's own sum, never what the post claimed.
	if got["total"] != 44.0 {
		t.Errorf("total stored as %#v, want 44", got["total"])
	}
}

func TestARepeatingGroupsCellsAreChecked(t *testing.T) {
	for _, c := range []struct {
		form url.Values
		want string
	}{
		{url.Values{}, "Line items: this field is required"},
		{url.Values{"items.0.product": {"Spanner"}}, "Line items, row 1, Product: choose one of the options offered"},
		{url.Values{"items.0.qty": {"two"}}, "Line items, row 1, Qty: enter a number"},
		{url.Values{"items.0.qty": {"1"}, "items.1.qty": {"1"}, "items.2.qty": {"1"}, "items.3.qty": {"1"}}, "Line items: send up to 3 rows"},
		{url.Values{"items.99999999999.qty": {"1"}}, "Line items: send up to 3 rows"},
	} {
		h, _ := guarded(map[string]string{"fields": orderFields})
		rec := browserPost(t, h, c.form)
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%v answered %d %s, want %q", c.form, rec.Code, rec.Body.String(), c.want)
		}
	}
}

// TestACalculationIsTheServersOwn: a calculated field is worked out from the
// stored answers; a formula that names nothing it can read gives no answer
// rather than an error, and dividing by zero gives none either.
func TestACalculationIsTheServersOwn(t *testing.T) {
	for formula, want := range map[string]any{
		"a * b + 1":     7.0,
		"(a + b) / 2":   2.5,
		"-a + 10 % 3":   nil, // % is not part of the language
		"a / 0":         nil,
		"a + missing":   2.0,
		"sum(a)":        nil,
		"a * 1e400":     nil,
		"((((((a))))))": 2.0,
	} {
		h, store := guarded(map[string]string{"fields": `[{"name":"a","type":"number"},{"name":"b","type":"number"},{"name":"c","type":"calculated","formula":"` + formula + `"}]`})
		if rec := postJSON(t, h, `{"a":2,"b":3}`); rec.Code != 202 {
			t.Fatalf("%s: answered %d %s", formula, rec.Code, rec.Body.String())
		}
		got, has := storedData(t, store)["c"]
		if want == nil && has {
			t.Errorf("%s stored %#v, want nothing", formula, got)
		}
		if want != nil && got != want {
			t.Errorf("%s stored %#v, want %v", formula, got, want)
		}
	}
}

// TestASignatureIsAPNGItKeeps: the signature pad posts a PNG as a data URL;
// it is stored like an upload, and anything else is refused.
func TestASignatureIsAPNGItKeeps(t *testing.T) {
	fields := `[{"name":"sig","label":"Signature","type":"signature","required":true}]`
	png := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	h, store := guarded(map[string]string{"fields": fields})
	if rec := postJSON(t, h, `{"sig":"`+png+`"}`); rec.Code != 202 {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	sig, _ := storedData(t, store)["sig"].(map[string]any)
	if sig["type"] != "image/png" || sig["name"] != "signature.png" || sig["data"] == "" {
		t.Errorf("stored %#v", sig)
	}
	for _, bad := range []string{
		"data:image/svg+xml;base64,PHN2Zz4=",
		"data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("<script>alert(1)</script>")),
		"data:image/png;base64," + strings.Repeat("A", maxSignatureBytes*2),
		"https://example.com/sig.png",
	} {
		h, _ := guarded(map[string]string{"fields": fields})
		if rec := postJSON(t, h, `{"sig":"`+bad+`"}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "Signature: sign in the box") {
			t.Errorf("%.40s answered %d %s", bad, rec.Code, rec.Body.String())
		}
	}
}

// TestTheComplexFieldsAreDrawn: the page draws a group's first row with a
// template for more, the calculation's formula for its live total, and the
// signature pad.
func TestTheComplexFieldsAreDrawn(t *testing.T) {
	h, _ := handlerFor(map[string]string{"path": "contact", "fields": strings.ReplaceAll(orderFields, `"max_rows":3,`, `"max_rows":3,"add_label":"Add item",`)})
	body := page(t, h, "contact")
	for _, want := range []string{
		`<div class="hf-group" data-group="items" data-max="3">`,
		`<select name="items.0.product" aria-label="Product">`,
		`<input type="number" name="items.0.qty" aria-label="Qty" step="any">`,
		`<button type="button" class="hf-add">Add item</button>`,
		`<output class="hf-calc" id="total" data-formula="sum(items.qty * items.price) + shipping" data-decimals="2">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	h, _ = handlerFor(map[string]string{"path": "contact", "fields": `[{"name":"sig","label":"Signature","type":"signature","required":true}]`})
	body = page(t, h, "contact")
	for _, want := range []string{
		`<canvas class="hf-pad" width="600" height="180" aria-label="Signature: draw with a finger or mouse">`,
		`<input type="hidden" name="sig" data-signature required>`,
		`<button type="button" class="hf-clear">Clear</button>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
}
