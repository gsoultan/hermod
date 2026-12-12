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
	"encoding/json"
	"regexp"
	"strings"
)

// maxLogoBytes bounds the inline logo a form may carry. The logo travels in
// the page itself on every visit, so it is a logo, not a photograph.
const maxLogoBytes = 200 << 10

var (
	hexColour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	logoURL   = regexp.MustCompile(`^data:image/(png|jpeg|webp|gif);base64,[A-Za-z0-9+/]+={0,2}$`)
)

// formStyle is how a form looks, as the builder saves it in form_style. Every
// value is checked against an allow list before it reaches the page, since
// it is written into a stylesheet: a value that is not on the list is
// replaced by the default.
type formStyle struct {
	Theme         string `json:"theme"`
	Accent        string `json:"accent"`
	Text          string `json:"text"`
	Page          string `json:"page"`
	Field         string `json:"field"`
	ButtonText    string `json:"button_text"`
	Font          string `json:"font"`
	Size          string `json:"size"`
	TitleWeight   string `json:"title_weight"`
	LabelCase     string `json:"label_case"`
	LabelPosition string `json:"label_position"`
	Width         string `json:"width"`
	Corners       string `json:"corners"`
	Spacing       string `json:"spacing"`
	Header        string `json:"header"`
	Align         string `json:"align"`
	Logo          string `json:"logo"`
}

type themeColours struct{ accent, text, page, field, card, buttonText string }

var themes = map[string]themeColours{
	"light":   {"#2563eb", "#111827", "#f6f7f9", "#ffffff", "#ffffff", "#ffffff"},
	"dark":    {"#60a5fa", "#f9fafb", "#0b0f17", "#1f2937", "#111827", "#0b0f17"},
	"minimal": {"#111827", "#111827", "#ffffff", "#ffffff", "#ffffff", "#ffffff"},
}

var (
	fontStacks = map[string]string{
		"system":  `-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Helvetica, Arial, sans-serif`,
		"inter":   `Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif`,
		"serif":   `Georgia, "Times New Roman", serif`,
		"mono":    `ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`,
		"rounded": `ui-rounded, "SF Pro Rounded", "Nunito", -apple-system, sans-serif`,
	}
	sizes    = map[string]string{"s": "14px", "m": "16px", "l": "18px"}
	radii    = map[string]string{"square": "2px", "rounded": "8px", "pill": "999px"}
	spacings = map[string]string{"compact": "14px", "normal": "20px", "relaxed": "28px"}
	widths   = map[string]string{"narrow": "520px", "normal": "640px", "wide": "880px"}
)

// parseStyle reads form_style, keeping only values on the allow lists.
func parseStyle(raw string) formStyle {
	var s formStyle
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &s)
	}
	s.Theme = oneOf(s.Theme, "light", "light", "dark", "auto", "minimal")
	base := themes[s.Theme]
	if s.Theme == "auto" {
		base = themes["light"]
	}
	s.Accent = colour(s.Accent, base.accent)
	s.Text = colour(s.Text, base.text)
	s.Page = colour(s.Page, base.page)
	s.Field = colour(s.Field, base.field)
	s.ButtonText = colour(s.ButtonText, base.buttonText)
	s.Font = keyOf(s.Font, fontStacks, "system")
	s.Size = keyOf(s.Size, sizes, "m")
	s.Corners = keyOf(s.Corners, radii, "rounded")
	s.Spacing = keyOf(s.Spacing, spacings, "normal")
	s.Width = keyOf(s.Width, widths, "normal")
	s.TitleWeight = oneOf(s.TitleWeight, "bold", "bold", "regular")
	s.LabelCase = oneOf(s.LabelCase, "normal", "normal", "upper")
	s.LabelPosition = oneOf(s.LabelPosition, "top", "top", "left")
	s.Header = oneOf(s.Header, "band", "band", "plain", "none")
	s.Align = oneOf(s.Align, "left", "left", "center")
	if len(s.Logo) > maxLogoBytes || !logoURL.MatchString(s.Logo) {
		s.Logo = ""
	}
	return s
}

func colour(v, fallback string) string {
	if hexColour.MatchString(v) {
		return strings.ToLower(v)
	}
	return fallback
}

func oneOf(v, fallback string, allowed ...string) string {
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	return fallback
}

func keyOf(v string, m map[string]string, fallback string) string {
	if _, ok := m[v]; ok {
		return v
	}
	return fallback
}

// bodyClass names the layout choices the stylesheet switches on.
func (s formStyle) bodyClass() string {
	return "hf-theme-" + s.Theme + " hf-labels-" + s.LabelPosition + " hf-header-" + s.Header +
		" hf-align-" + s.Align + " hf-title-" + s.TitleWeight + " hf-labels-" + s.LabelCase
}

// css is the page's stylesheet. Every value in it came through parseStyle.
func (s formStyle) css() string {
	card := themes["light"].card
	if t, ok := themes[s.Theme]; ok {
		card = t.card
	}
	var b strings.Builder
	b.WriteString(":root{--accent:" + s.Accent + ";--text:" + s.Text + ";--page:" + s.Page + ";--field:" + s.Field +
		";--card:" + card + ";--button-text:" + s.ButtonText + ";--font:" + fontStacks[s.Font] + ";--size:" + sizes[s.Size] +
		";--radius:" + radii[s.Corners] + ";--gap:" + spacings[s.Spacing] + ";--width:" + widths[s.Width] + "}")
	if s.Theme == "auto" {
		d := themes["dark"]
		b.WriteString("@media (prefers-color-scheme: dark){:root{--text:" + d.text + ";--page:" + d.page + ";--field:" + d.field +
			";--card:" + d.card + "}}")
	}
	b.WriteString(pageCSS)
	return b.String()
}

// pageCSS is the fixed part of the stylesheet; the variables above carry
// every choice the builder offers.
const pageCSS = `
*{box-sizing:border-box}
body{font-family:var(--font);font-size:var(--size);line-height:1.5;color:var(--text);background:var(--page);margin:0;padding:40px 16px}
.card{max-width:var(--width);margin:0 auto;background:var(--card);border-radius:min(var(--radius),16px);box-shadow:0 2px 12px rgba(0,0,0,.06);overflow:hidden;border:1px solid color-mix(in srgb,var(--text) 10%,transparent)}
.hf-theme-minimal .card{box-shadow:none;border:none;background:transparent}
.hf-header-band .card{border-top:6px solid var(--accent)}
.head{padding:28px 32px 8px}
.hf-header-none .head h1,.hf-header-none .head .desc{display:none}
.hf-align-center .head{text-align:center}
.hf-logo{max-height:56px;max-width:200px;display:block;margin:0 0 12px}
.hf-align-center .hf-logo{margin:0 auto 12px}
h1{margin:0 0 6px;font-size:1.6em;line-height:1.25}
.hf-title-regular h1{font-weight:400}
.desc{color:color-mix(in srgb,var(--text) 65%,transparent);margin:0 0 8px;white-space:pre-line}
form{padding:16px 32px 32px;display:grid;grid-template-columns:repeat(12,minmax(0,1fr));column-gap:16px}
.field,.hf-heading,.hf-text,.hf-divider,.hf-actions,.hf-captcha{grid-column:span 12}
.field{margin-bottom:var(--gap)}
.col-1{grid-column:span 1}.col-2{grid-column:span 2}.col-3{grid-column:span 3}.col-4{grid-column:span 4}.col-5{grid-column:span 5}.col-6{grid-column:span 6}
.col-7{grid-column:span 7}.col-8{grid-column:span 8}.col-9{grid-column:span 9}.col-10{grid-column:span 10}.col-11{grid-column:span 11}.col-12{grid-column:span 12}
label{display:block;margin-bottom:6px;font-weight:600;font-size:.875em}
.hf-labels-upper label{text-transform:uppercase;letter-spacing:.04em;font-size:.75em}
.hf-labels-left .field{display:grid;grid-template-columns:minmax(120px,32%) 1fr;column-gap:16px;align-items:start}
.hf-labels-left .field>label:first-child{padding-top:10px}
.hf-labels-left .field>:not(label:first-child){grid-column:2}
.req{color:#dc2626}
input:not([type=radio]):not([type=checkbox]):not([type=range]):not([type=file]),textarea,select{width:100%;padding:10px 12px;border:1px solid color-mix(in srgb,var(--text) 22%,transparent);border-radius:var(--radius);background:var(--field);color:var(--text);font:inherit}
textarea{min-height:100px;resize:vertical;border-radius:min(var(--radius),12px)}
select[multiple]{border-radius:min(var(--radius),12px)}
input:focus,textarea:focus,select:focus{outline:2px solid var(--accent);outline-offset:1px}
input[type=radio],input[type=checkbox],input[type=range]{accent-color:var(--accent)}
input[type=file]{font:inherit;width:100%;padding:12px;border:1px dashed color-mix(in srgb,var(--text) 30%,transparent);border-radius:min(var(--radius),12px);background:var(--field)}
.choice{display:flex;gap:8px;align-items:center;margin:6px 0;font-weight:400;font-size:1em}
fieldset.hf-rating{border:none;margin:0;padding:0;min-width:0}
fieldset.hf-rating legend{padding:0;margin-bottom:6px;font-weight:600;font-size:.875em}
.hf-stars{display:inline-flex;flex-direction:row-reverse;gap:4px}
.hf-stars input{position:absolute;opacity:0;width:1px;height:1px}
.hf-stars label{font-size:1.8em;line-height:1;margin:0;cursor:pointer;color:color-mix(in srgb,var(--text) 22%,transparent)}
.hf-stars input:checked~label,.hf-stars label:hover,.hf-stars label:hover~label{color:var(--accent)}
.hf-stars input:focus-visible+label{outline:2px solid var(--accent);outline-offset:2px;border-radius:4px}
fieldset.hf-group-set{border:none;margin:0;padding:0;min-width:0}
fieldset.hf-group-set>legend{padding:0;margin-bottom:6px;font-weight:600;font-size:.875em}
.hf-row{display:flex;gap:8px;align-items:flex-end;margin-bottom:8px;padding:10px;border:1px solid color-mix(in srgb,var(--text) 12%,transparent);border-radius:min(var(--radius),12px)}
.hf-cell{flex:1;min-width:0}
.hf-cell-label{display:block;font-size:.75em;font-weight:600;margin-bottom:4px;color:color-mix(in srgb,var(--text) 70%,transparent)}
.hf-remove,.hf-add,.hf-clear{width:auto;background:transparent;color:var(--accent);border:1px dashed color-mix(in srgb,var(--accent) 60%,transparent);padding:8px 14px;font-weight:600}
.hf-remove{border:none;color:color-mix(in srgb,var(--text) 55%,transparent);font-size:1.2em;padding:6px 10px}
.hf-calc{display:block;font-size:1.4em;font-weight:700;color:var(--accent);padding:6px 0}
.hf-sig canvas{display:block;width:100%;height:auto;aspect-ratio:10/3;touch-action:none;background:var(--field);border:1px solid color-mix(in srgb,var(--text) 22%,transparent);border-radius:min(var(--radius),12px);cursor:crosshair}
.hf-sig.hf-invalid canvas{border-color:#dc2626}
.hf-clear{margin-top:6px;border:none;padding:4px 0}
.help{font-size:.8em;color:color-mix(in srgb,var(--text) 60%,transparent);margin-top:4px}
.row{display:flex;gap:16px}.row>div{flex:1}
.hf-heading{margin:8px 0 12px;line-height:1.3}
.hf-text{margin:0 0 var(--gap);color:color-mix(in srgb,var(--text) 80%,transparent)}
.hf-divider{border:none;border-top:1px solid color-mix(in srgb,var(--text) 14%,transparent);margin:4px 0 var(--gap);width:100%}
.hf-actions{margin-top:8px;display:flex;gap:12px}
.hf-page{display:contents}.hf-page[hidden],.field[hidden],button[hidden]{display:none}
.hf-step{grid-column:span 12;font-size:.8em;font-weight:600;color:var(--accent);margin-bottom:12px}
.hf-back{background:transparent;color:var(--text);border:1px solid color-mix(in srgb,var(--text) 22%,transparent)}
.hf-preview-note{grid-column:span 12;text-align:center;font-size:.85em;color:var(--accent);margin:10px 0 0}
.hf-count{font-size:.75em;text-align:right;color:color-mix(in srgb,var(--text) 55%,transparent);margin-top:2px}
button{background:var(--accent);color:var(--button-text);border:none;padding:12px 20px;border-radius:var(--radius);cursor:pointer;font:inherit;font-weight:600;width:100%}
button:hover{filter:brightness(.92)}
@media (max-width:600px){body{padding:0}.card{border-radius:0;border:none}.head{padding:24px 20px 4px}form{padding:12px 20px 28px}
[class*=col-]{grid-column:span 12}.hf-labels-left .field{display:block}.hf-labels-left .field>label:first-child{padding-top:0}.row{flex-direction:column;gap:0}.hf-row{flex-wrap:wrap}.hf-cell{flex:1 1 100%}}
`
