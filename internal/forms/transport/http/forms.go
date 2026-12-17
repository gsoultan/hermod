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
	"cmp"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/forms/options"
	"github.com/gsoultan/hermod/internal/storage"
	sourceform "github.com/gsoultan/hermod/pkg/comm/source/form"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

type FormField struct {
	ID string `json:"id"`
	// Input fields
	Name     string   `json:"name"`
	Label    string   `json:"label"`
	Type     string   `json:"type"`
	Required bool     `json:"required"`
	Options  []string `json:"options"`
	// OptionsSource loads a choice field's options from an API or a database
	// instead of Options; see internal/forms/options.
	OptionsSource   *options.Source `json:"options_source,omitempty"`
	Placeholder     string          `json:"placeholder"`
	Help            string          `json:"help"`
	NumberKind      string          `json:"number_kind"`
	Render          string          `json:"render"`
	VerifyEmail     bool            `json:"verify_email"`
	RejectIfInvalid bool            `json:"reject_if_invalid"`
	Min             float64         `json:"min"`
	Max             float64         `json:"max"`
	Step            float64         `json:"step"`
	StartLabel      string          `json:"start_label"`
	MinLength       int             `json:"min_length"`
	MaxLength       int             `json:"max_length"`
	Rows            int             `json:"rows"`
	// Uploads (image and file fields)
	Accept    []string `json:"accept"` // MIME types; empty takes the type's defaults
	MaxSizeMB int      `json:"max_size_mb"`
	MaxFiles  int      `json:"max_files"`
	EndLabel  string   `json:"end_label"`
	// Layout metadata
	Section string `json:"section"`
	Width   string `json:"width"`   // auto | half | full
	ColSpan int    `json:"colSpan"` // 1..12 grid columns; overrides Width
	// Repeating group (type table), calculated field
	Table    *TableConfig `json:"table"`
	MaxRows  int          `json:"max_rows"`
	AddLabel string       `json:"add_label"`
	Formula  string       `json:"formula"`
	Decimals *int         `json:"decimals"`
	// Show the field only when another field's answer meets a condition
	DependsOn string `json:"dependsOn"`
	Operator  string `json:"operator"` // eq | ne | gt | lt | includes | set | unset
	Value     any    `json:"value"`
	// Layout-only content
	Content string `json:"content"` // for heading/text_block
	Level   int    `json:"level"`   // 1..3 for heading

	// Set when the page is drawn or a submission checked, never saved.
	loaded     []options.Option
	loadFailed bool
}

// HandleForm receives form submissions (JSON, x-www-form-urlencoded, or multipart)
func (h *FormHandler) RegisterFormRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/forms/{path...}", h.HandleForm)
	mux.HandleFunc("GET /api/forms/{path...}", h.HandleForm)
	// Public generated form page
	mux.HandleFunc("GET /forms/{path...}", h.ServeFormPage)
	mux.HandleFunc("GET /forms/_hermod/form.js", serveFormScript) // formScriptPath
	// The builder's preview: created by someone who may edit forms, shown by
	// an unguessable link the builder frames.
	mux.Handle("POST /api/form-preview", h.EditorOnly(h.CreatePreview))
	mux.HandleFunc("GET /forms/_preview/{id}", h.ServePreview)
	// The builder's Test button for a field whose choices are loaded.
	mux.Handle("POST /api/form-options/test", h.EditorOnly(h.TestOptions))
}

func (h *FormHandler) HandleForm(w http.ResponseWriter, r *http.Request) {
	sendErr := func(msg string, code int) {
		if h.WantsHTML(r) {
			http.Error(w, msg, code)
		} else {
			h.JsonError(w, msg, code)
		}
	}

	path := r.PathValue("path")
	if path == "" {
		sendErr("Path is required", http.StatusBadRequest)
		return
	}
	// A GET is not a submission: a link, a crawler or an <img> on another site
	// would otherwise file an empty one for every visit.
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		sendErr("Send the form with POST", http.StatusMethodNotAllowed)
		return
	}
	fullPath := sourceform.CanonicalPath(path)

	src := h.formSource(r, fullPath)
	sourceID, srcCfg := src.ID, map[string]string(src.Config)
	if sourceID == "" {
		sendErr("Form not found", http.StatusNotFound)
		return
	}

	// Rate limiting
	limit := 60 // default 60 per hour
	if l, err := strconv.Atoi(srcCfg["rate_limit"]); err == nil && l > 0 {
		limit = l
	}
	if h.IsRateLimited(r, sourceID, limit) {
		sendErr("Too many requests", http.StatusTooManyRequests)
		return
	}

	maxBytes := int64(DefaultMaxSubmissionMB) << 20
	if mb, err := strconv.Atoi(srcCfg["max_submission_mb"]); err == nil && mb > 0 {
		maxBytes = int64(mb) << 20
	}
	payload, status, err := readSubmission(w, r, maxBytes)
	if err != nil {
		sendErr(err.Error(), status)
		return
	}

	// Bot protection: the honeypot and, when configured, Turnstile. The time
	// check is the signed token below, not the cookies this would read.
	enableBot := srcCfg["bot_protection"] != "false"
	if err := h.BotProtectionCheck(r, payload, enableBot, 0, srcCfg); err != nil {
		sendErr(err.Error(), http.StatusForbidden)
		return
	}
	if enableBot && !strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		minMs := 2000 // default 2 seconds
		if m, err := strconv.Atoi(srcCfg["min_submit_time"]); err == nil && m >= 0 {
			minMs = m
		}
		token, _ := payload["hf_token"].(string)
		if err := checkFormToken(token, sourceID, time.Duration(minMs)*time.Millisecond, time.Now()); err != nil {
			sendErr(err.Error(), http.StatusForbidden)
			return
		}
	}

	// A field list that will not parse is refused rather than treated as empty.
	// Discarding this error left `fields` empty, so every required-field check
	// was silently skipped — malformed stored configuration turned validation
	// off and the submission was accepted with nothing in it.
	var fields []FormField
	if fStr := srcCfg["fields"]; fStr != "" {
		if err := json.Unmarshal([]byte(fStr), &fields); err != nil {
			sendErr("this form's field definitions could not be read, so its required "+
				"fields cannot be checked", http.StatusInternalServerError)
			return
		}
	}

	// A field's choices loaded from an API or a database are what its answer
	// is checked against.
	fields, err = h.loadChoices(r.Context(), src.VHost, fields, true)
	if err != nil {
		sendErr(err.Error(), http.StatusServiceUnavailable)
		return
	}

	// A field its rule hides was not asked: none of its checks apply, and
	// whatever a post carries for it is not stored.
	fields = askedFields(fields, payload)
	maxText, _ := strconv.Atoi(srcCfg["max_text_length"])
	answers, err := checkAnswers(fields, payload, paramKeys(srcCfg["form_param_keys"]), maxText)
	if err != nil {
		sendErr(err.Error(), http.StatusBadRequest)
		return
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}
	if err := checkUploads(fields, r.MultipartForm, answers); err != nil {
		sendErr(err.Error(), http.StatusBadRequest)
		return
	}
	if err := checkEmailDomains(r.Context(), fields, answers); err != nil {
		sendErr(err.Error(), http.StatusBadRequest)
		return
	}
	mergeExtraParams(answers, srcCfg["form_extra_params"])

	msgID := uuid.New().String()
	body, err := json.Marshal(answers)
	if err != nil {
		sendErr("the answers could not be saved", http.StatusBadRequest)
		return
	}

	submission := storage.FormSubmission{
		ID:        msgID,
		Timestamp: time.Now(),
		Path:      fullPath,
		Data:      body,
		Status:    "pending",
	}
	// The driver's error names the database, its user and its host: it goes to
	// the log, and the visitor is told only that it failed.
	if err := h.Storage.CreateFormSubmission(r.Context(), submission); err != nil {
		slog.Error("form: saving a submission failed", "path", fullPath, "source", sourceID, "error", err)
		sendErr("Your submission could not be saved. Please try again.", http.StatusInternalServerError)
		return
	}

	// A parked workflow reads nothing until something wakes it; the saved path
	// is what WakeUpWorkflow matches the source by.
	h.WakeUpWorkflow(r.Context(), "form", srcCfg["path"])

	h.RecordAuditLog(r, "INFO", "Form submitted: "+path, "form_submit", "", sourceID, "", answers)

	if h.WantsHTML(r) {
		if redirect, ok := safeRedirect(srcCfg["redirect_url"]); ok {
			// The address is the source's saved setting, checked by safeRedirect
			// to be an http(s) URL or a path on this site.
			http.Redirect(w, r, redirect, http.StatusFound) //nolint:gosec // G710: an admin-saved address, limited to http(s) or a local path.
			return
		}
		setPageSecurityHeaders(w, false)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		msg := cmp.Or(srcCfg["success_message"], "Your submission has been received.")
		_, _ = w.Write([]byte("<!DOCTYPE html><meta charset=\"utf-8\"><title>Thank you</title><h1>Thank you!</h1><p>" + h.HtmlEscape(msg) + "</p>")) //nolint:gosec // G705: msg is HTML-escaped and the page's CSP allows no script.
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "dispatched", "id": msgID})
}

// formSource finds the form source served at a canonical path; its ID is
// empty when there is none.
func (h *FormHandler) formSource(r *http.Request, fullPath string) storage.Source {
	sources, _, err := h.Storage.ListSources(r.Context(), storage.CommonFilter{})
	if err != nil {
		return storage.Source{}
	}
	for _, src := range sources {
		if src.Type == "form" && sourceform.CanonicalPath(src.Config["path"]) == fullPath {
			return src
		}
	}
	return storage.Source{}
}

// ServeFormPage renders a public HTML form for a configured form source path.
func (h *FormHandler) ServeFormPage(w http.ResponseWriter, r *http.Request) {
	path := r.PathValue("path")
	if !handlers.IsValidFormPath(path) {
		http.Error(w, "Invalid form path", http.StatusBadRequest)
		return
	}
	fullPath := sourceform.CanonicalPath(path)

	src := h.formSource(r, fullPath)
	if src.ID == "" {
		http.NotFound(w, r)
		return
	}
	h.renderPage(w, r, src.ID, src.VHost, fullPath, src.Config, false)
}

// writeHead opens the page: its styles, then the card's logo, title and
// description.
func (h *FormHandler) writeHead(sb *strings.Builder, title, description string, style formStyle) {
	sb.WriteString("<!DOCTYPE html><html><head>")
	sb.WriteString("<title>" + h.HtmlEscape(title) + "</title>")
	sb.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">")
	sb.WriteString("<style>" + style.css() + "</style></head>")
	sb.WriteString("<body class=\"" + style.bodyClass() + "\"><div class=\"card\"><div class=\"head\">")
	if style.Logo != "" {
		sb.WriteString("<img class=\"hf-logo\" src=\"" + style.Logo + "\" alt=\"\">")
	}
	sb.WriteString("<h1>" + h.HtmlEscape(title) + "</h1>")
	if description != "" {
		sb.WriteString("<p class=\"desc\">" + h.HtmlEscape(description) + "</p>")
	}
	sb.WriteString("</div>")
}

// renderPage draws a form. A preview draws the same page with nothing to
// post it with: no token, and a script that stops the submit.
func (h *FormHandler) renderPage(w http.ResponseWriter, r *http.Request, sourceID, vhost, fullPath string, cfg map[string]string, preview bool) {
	title := cmp.Or(cfg["form_title"], cfg["title"], "Submit Form")
	description := cmp.Or(cfg["form_description"], cfg["description"])

	// The same refusal when rendering: a form drawn from field definitions that
	// would not parse is an empty form, which looks like a form with no fields
	// rather than a broken one.
	var fields []FormField
	if fStr := cfg["fields"]; fStr != "" {
		if err := json.Unmarshal([]byte(fStr), &fields); err != nil {
			http.Error(w, "this form's field definitions could not be read", http.StatusInternalServerError)
			return
		}
	}
	fields, _ = h.loadChoices(r.Context(), vhost, fields, false)

	// The token that proves the form was sent from this page, and when it was
	// served. It travels in the form rather than in cookies, which a browser
	// withholds from a form embedded on another site.
	token := ""
	if !preview {
		token = issueFormToken(sourceID, time.Now())
	}

	var sb strings.Builder
	h.writeHead(&sb, title, description, parseStyle(cfg["form_style"]))
	sb.WriteString("<form data-hermod method=\"POST\" action=\"" + h.HtmlEscape(fullPath) + "\" enctype=\"multipart/form-data\">")
	if preview {
		sb.WriteString("<input type=\"hidden\" data-preview>")
	} else {
		sb.WriteString("<input type=\"hidden\" name=\"hf_token\" value=\"" + h.HtmlEscape(token) + "\">")
	}
	// Honeypot: a text box people never see or reach, which form-filling bots
	// fill in. A hidden input is skipped by most of them.
	sb.WriteString("<div aria-hidden=\"true\" style=\"position:absolute;left:-10000px;top:auto;width:1px;height:1px;overflow:hidden\"><label>Leave this empty<input type=\"text\" name=\"website\" value=\"\" tabindex=\"-1\" autocomplete=\"off\"></label></div>")
	for _, k := range paramKeys(cfg["form_param_keys"]) {
		if v := r.URL.Query().Get(k); v != "" {
			sb.WriteString("<input type=\"hidden\" name=\"" + h.HtmlEscape(k) + "\" value=\"" + h.HtmlEscape(v) + "\">")
		}
	}

	h.writeFields(&sb, fields)

	submitLabel := cmp.Or(cfg["submit_label"], "Submit")
	// The captcha the server checks when a secret is set, drawn only when the
	// site key that goes with it is set too.
	captcha := cfg["turnstile_secret"] != "" && cfg["turnstile_site_key"] != ""
	if captcha {
		sb.WriteString("<div class=\"hf-captcha\"><div class=\"cf-turnstile\" data-sitekey=\"" + h.HtmlEscape(cfg["turnstile_site_key"]) + "\"></div></div>")
		sb.WriteString("<script src=\"" + turnstileOrigin + "/turnstile/v0/api.js\" async defer></script>")
	}
	sb.WriteString("<div class=\"hf-actions\"><button type=\"submit\">" + h.HtmlEscape(submitLabel) + "</button></div>")
	sb.WriteString("</form></div>")
	writeFormScript(&sb, preview)
	sb.WriteString("</body></html>")

	setPageSecurityHeaders(w, captcha)
	if preview {
		allowInlineFormScript(w)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(sb.String()))
}

// ServeFormScript returns a small JS snippet to embed a form.
func (h *FormHandler) ServeFormScript(w http.ResponseWriter, r *http.Request) {
	path := r.PathValue("path")
	if !handlers.IsValidFormPath(path) {
		http.Error(w, "Invalid form path", http.StatusBadRequest)
		return
	}

	// JSON-encode the validated path so it is safely embedded as a JS string
	// literal, preventing any breakout even if the allow-list changes.
	encodedPath, err := json.Marshal(path)
	if err != nil {
		http.Error(w, "Invalid form path", http.StatusBadRequest)
		return
	}
	pathLiteral := string(encodedPath)

	script := `(function() {
    function init() {
        const formPath = ` + pathLiteral + `;
        const containers = document.querySelectorAll('[data-hermod-form="' + formPath + '"]');
        containers.forEach(container => {
            const iframe = document.createElement('iframe');
            iframe.src = window.location.origin + '/forms/' + formPath;
            iframe.style.width = '100%';
            iframe.style.border = 'none';
            iframe.style.overflow = 'hidden';
            iframe.style.minHeight = '500px';
            container.appendChild(iframe);

            window.addEventListener('message', function(e) {
                if (e.data.type === 'hermod-resize') {
                    iframe.style.height = e.data.height + 'px';
                }
            });
        });
    }

    if (document.readyState === 'loading') {
        document.addEventListener('DOMContentLoaded', init);
    } else {
        init();
    }
})();`

	w.Header().Set("Content-Type", "application/javascript")
	_, _ = w.Write([]byte(script))
}

func (h *FormHandler) RenderField(f FormField) string {
	if item, ok := h.layoutItem(f); ok {
		return item
	}
	if f.Name == "" {
		return ""
	}
	label := f.Label
	if label == "" {
		label = cases.Title(language.English).String(strings.ReplaceAll(f.Name, "_", " "))
	}
	star := ""
	requiredAttr := ""
	if f.Required {
		star = " <span class=\"req\">*</span>"
		requiredAttr = " required"
	}
	placeholderAttr := ""
	if f.Placeholder != "" {
		placeholderAttr = " placeholder=\"" + h.HtmlEscape(f.Placeholder) + "\""
	}
	helpHTML := ""
	if f.Help != "" {
		helpHTML = "<div class=\"help\">" + h.HtmlEscape(f.Help) + "</div>"
	}
	colClass := columnClass(f)
	var sb strings.Builder
	ifAttr := ""
	if r := ruleAttr(f); r != "" {
		ifAttr = " data-if=\"" + h.HtmlEscape(r) + "\""
	}
	name := h.HtmlEscape(f.Name)
	kind := strings.ToLower(f.Type)
	if kind == "hidden" {
		return "<input type=\"hidden\" name=\"" + name + "\" value=\"" + h.HtmlEscape(ruleValue(f.Value)) + "\">"
	}
	sb.WriteString("<div class=\"field " + colClass + "\"" + ifAttr + ">")
	switch kind {
	case "consent":
		sb.WriteString("<label class=\"choice\"><input type=\"checkbox\" id=\"" + name + "\" name=\"" + name + "\" value=\"yes\"" + requiredAttr + "> " + h.HtmlEscape(label) + star + "</label>")
		sb.WriteString(helpHTML + "</div>")
		return sb.String()
	case "table":
		sb.WriteString("<fieldset class=\"hf-group-set\"><legend>" + h.HtmlEscape(label) + star + "</legend>")
		h.writeGroup(&sb, f)
		sb.WriteString("</fieldset>" + helpHTML + "</div>")
		return sb.String()
	case "signature":
		sb.WriteString("<label>" + h.HtmlEscape(label) + star + "</label><div class=\"hf-sig\">")
		sb.WriteString("<canvas class=\"hf-pad\" width=\"600\" height=\"180\" aria-label=\"" + h.HtmlEscape(label) + ": draw with a finger or mouse\"></canvas>")
		sb.WriteString("<input type=\"hidden\" name=\"" + name + "\" data-signature" + requiredAttr + ">")
		sb.WriteString("<button type=\"button\" class=\"hf-clear\">Clear</button></div>" + helpHTML + "</div>")
		return sb.String()
	case "calculated":
		decimals := 2
		if f.Decimals != nil {
			decimals = min(max(*f.Decimals, 0), 10)
		}
		sb.WriteString("<label for=\"" + name + "\">" + h.HtmlEscape(label) + "</label>")
		sb.WriteString("<output class=\"hf-calc\" id=\"" + name + "\" data-formula=\"" + h.HtmlEscape(f.Formula) + "\" data-decimals=\"" + strconv.Itoa(decimals) + "\">0</output>")
		sb.WriteString(helpHTML + "</div>")
		return sb.String()
	case "rating":
		sb.WriteString("<fieldset class=\"hf-rating\"><legend>" + h.HtmlEscape(label) + star + "</legend><div class=\"hf-stars\">")
		top := ratingMax(f)
		for n := top; n >= 1; n-- {
			id := name + "-" + strconv.Itoa(n)
			sb.WriteString("<input type=\"radio\" id=\"" + id + "\" name=\"" + name + "\" value=\"" + strconv.Itoa(n) + "\"" + requiredAttr + "><label for=\"" + id + "\" title=\"" + strconv.Itoa(n) + " of " + strconv.Itoa(top) + "\">★</label>")
		}
		sb.WriteString("</div></fieldset>" + helpHTML + "</div>")
		return sb.String()
	}
	sb.WriteString("<label for=\"" + name + "\">" + h.HtmlEscape(label) + star + "</label>")
	switch kind {
	case "phone":
		sb.WriteString("<input type=\"tel\" id=\"" + name + "\" name=\"" + name + "\" autocomplete=\"tel\" inputmode=\"tel\" maxlength=\"20\"" + placeholderAttr + requiredAttr + "/>")
	case "url":
		sb.WriteString("<input type=\"url\" id=\"" + name + "\" name=\"" + name + "\" inputmode=\"url\" maxlength=\"2048\"" + placeholderAttr + requiredAttr + "/>")
	case "textarea":
		rows := ""
		if f.Rows > 0 {
			rows = " rows=\"" + strconv.Itoa(f.Rows) + "\""
		}
		sb.WriteString("<textarea id=\"" + h.HtmlEscape(f.Name) + "\" name=\"" + h.HtmlEscape(f.Name) + "\"" + rows + lengthAttrs(f) + placeholderAttr + requiredAttr + "></textarea>")
	case "text":
		sb.WriteString("<input type=\"text\" id=\"" + h.HtmlEscape(f.Name) + "\" name=\"" + h.HtmlEscape(f.Name) + "\"" + lengthAttrs(f) + placeholderAttr + requiredAttr + "/>")
	case "number":
		stepAttr := " step=\"any\""
		if strings.ToLower(f.NumberKind) == "integer" {
			stepAttr = " step=\"1\""
		}
		sb.WriteString("<input type=\"number\" id=\"" + h.HtmlEscape(f.Name) + "\" name=\"" + h.HtmlEscape(f.Name) + "\"" + stepAttr + placeholderAttr + requiredAttr + "/>")
	case "email":
		sb.WriteString("<input type=\"email\" id=\"" + h.HtmlEscape(f.Name) + "\" name=\"" + h.HtmlEscape(f.Name) + "\"" + placeholderAttr + requiredAttr + "/>")
	case "date":
		sb.WriteString("<input type=\"date\" id=\"" + h.HtmlEscape(f.Name) + "\" name=\"" + h.HtmlEscape(f.Name) + "\"" + placeholderAttr + requiredAttr + "/>")
	case "datetime":
		sb.WriteString("<input type=\"datetime-local\" id=\"" + h.HtmlEscape(f.Name) + "\" name=\"" + h.HtmlEscape(f.Name) + "\"" + placeholderAttr + requiredAttr + "/>")
	case "date_range":
		left := "Start"
		right := "End"
		if f.StartLabel != "" {
			left = f.StartLabel
		}
		if f.EndLabel != "" {
			right = f.EndLabel
		}
		sb.WriteString("<div class=\"row\"><div><label>" + h.HtmlEscape(left) + star + "</label><input type=\"date\" name=\"" + h.HtmlEscape(f.Name) + "_start\"" + requiredAttr + "/></div><div><label>" + h.HtmlEscape(right) + star + "</label><input type=\"date\" name=\"" + h.HtmlEscape(f.Name) + "_end\"" + requiredAttr + "/></div></div>")
	case "image", "file":
		accept := f.Accept
		if len(accept) == 0 {
			accept = fileTypes
			if strings.EqualFold(f.Type, "image") {
				accept = imageTypes
			}
		}
		multiple := ""
		if f.MaxFiles > 1 {
			multiple = " multiple"
		}
		sb.WriteString("<input type=\"file\" accept=\"" + h.HtmlEscape(strings.Join(accept, ",")) + "\" id=\"" + h.HtmlEscape(f.Name) + "\" name=\"" + h.HtmlEscape(f.Name) + "\"" + multiple + requiredAttr + "/>")
	case "multiple":
		if f.loadFailed {
			sb.WriteString(choicesUnavailable)
			break
		}
		if f.Render == "checkbox" {
			for _, opt := range f.choices() {
				sb.WriteString("<label class=\"choice\"><input type=\"checkbox\" name=\"" + name + "\" value=\"" + h.HtmlEscape(opt.Value) + "\"> " + h.HtmlEscape(opt.Label) + "</label>")
			}
			break
		}
		sb.WriteString("<select multiple id=\"" + h.HtmlEscape(f.Name) + "\" name=\"" + h.HtmlEscape(f.Name) + "\"" + requiredAttr + ">")
		for _, opt := range f.choices() {
			sb.WriteString("<option value=\"" + h.HtmlEscape(opt.Value) + "\">" + h.HtmlEscape(opt.Label) + "</option>")
		}
		sb.WriteString("</select>")
	case "one":
		if f.loadFailed {
			sb.WriteString(choicesUnavailable)
			break
		}
		if f.Render == "radio" {
			for _, opt := range f.choices() {
				sb.WriteString("<label class=\"choice\"><input type=\"radio\" name=\"" + h.HtmlEscape(f.Name) + "\" value=\"" + h.HtmlEscape(opt.Value) + "\"" + requiredAttr + ">" + h.HtmlEscape(opt.Label) + "</label>")
			}
		} else {
			sb.WriteString("<select id=\"" + h.HtmlEscape(f.Name) + "\" name=\"" + h.HtmlEscape(f.Name) + "\"" + requiredAttr + ">")
			sb.WriteString("<option value=\"\" disabled selected>Select…</option>")
			for _, opt := range f.choices() {
				sb.WriteString("<option value=\"" + h.HtmlEscape(opt.Value) + "\">" + h.HtmlEscape(opt.Label) + "</option>")
			}
			sb.WriteString("</select>")
		}
	case "scale":
		minAttr := ""
		if f.Min != 0 {
			minAttr = fmt.Sprintf(" min=\"%v\"", f.Min)
		}
		maxAttr := ""
		if f.Max != 0 {
			maxAttr = fmt.Sprintf(" max=\"%v\"", f.Max)
		}
		stepAttr := ""
		if f.Step != 0 {
			stepAttr = fmt.Sprintf(" step=\"%v\"", f.Step)
		}
		sb.WriteString("<input type=\"range\" id=\"" + h.HtmlEscape(f.Name) + "\" name=\"" + h.HtmlEscape(f.Name) + "\"" + minAttr + maxAttr + stepAttr + requiredAttr + "/>")
	default:
		sb.WriteString("<input type=\"text\" id=\"" + h.HtmlEscape(f.Name) + "\" name=\"" + h.HtmlEscape(f.Name) + "\"" + placeholderAttr + requiredAttr + "/>")
	}
	sb.WriteString(helpHTML)
	sb.WriteString("</div>")
	return sb.String()
}

// choicesUnavailable stands in for a choice field whose choices did not load.
const choicesUnavailable = "<p class=\"help hf-unavailable\" role=\"alert\">The choices for this question could not be loaded. Please try again later.</p>"

// formValue is what one posted key carries: its value, or every value when
// the browser sent several, as a multiple-choice question does for each
// ticked option. Keeping only the first dropped the rest without a word.
func formValue(v []string) any {
	switch len(v) {
	case 0:
		return ""
	case 1:
		return v[0]
	default:
		return v
	}
}

// lengthAttrs are the text limits the server enforces, told to the browser so
// a person learns of them while typing rather than after sending.
func lengthAttrs(f FormField) string {
	var a string
	if f.MinLength > 0 {
		a += " minlength=\"" + strconv.Itoa(f.MinLength) + "\""
	}
	if f.MaxLength > 0 {
		a += " maxlength=\"" + strconv.Itoa(f.MaxLength) + "\""
	}
	return a
}

// columnClass is the grid span a field takes: its column count when set,
// else half or the full row. A phone always gives every field the full row.
func columnClass(f FormField) string {
	if f.ColSpan >= 1 && f.ColSpan <= 12 {
		return "col-" + strconv.Itoa(f.ColSpan)
	}
	if strings.EqualFold(f.Width, "half") {
		return "col-6"
	}
	return "col-12"
}

// layoutItem draws the parts of a form that ask nothing: headings,
// paragraphs and separators. Page breaks are drawn by the page itself.
func (h *FormHandler) layoutItem(f FormField) (string, bool) {
	switch strings.ToLower(f.Type) {
	case "heading":
		level := strconv.Itoa(min(max(f.Level, 1), 3) + 1) // h1 is the form's title
		return "<h" + level + " class=\"hf-heading\">" + h.HtmlEscape(f.Content) + "</h" + level + ">", true
	case "text_block":
		return "<p class=\"hf-text\">" + strings.ReplaceAll(h.HtmlEscape(f.Content), "\n", "<br>") + "</p>", true
	case "divider":
		return "<hr class=\"hf-divider\">", true
	}
	return "", false
}

// writeFields draws the form's fields, in pages when it has page breaks.
func (h *FormHandler) writeFields(sb *strings.Builder, fields []FormField) {
	paged := slices.ContainsFunc(fields, func(f FormField) bool { return strings.EqualFold(f.Type, "page_break") })
	if !paged {
		for _, f := range fields {
			sb.WriteString(h.RenderField(f))
		}
		return
	}
	n := 1
	sb.WriteString("<section class=\"hf-page\" data-page=\"1\">")
	for _, f := range fields {
		if strings.EqualFold(f.Type, "page_break") {
			n++
			sb.WriteString("</section><section class=\"hf-page\" data-page=\"" + strconv.Itoa(n) + "\">")
			continue
		}
		sb.WriteString(h.RenderField(f))
	}
	sb.WriteString("</section>")
}

// writeGroup draws a repeating group's first row; the page's script adds
// more from it, up to the group's limit, renumbering each row's names.
func (h *FormHandler) writeGroup(sb *strings.Builder, f FormField) {
	limit := maxTableRows
	if f.MaxRows > 0 && f.MaxRows < limit {
		limit = f.MaxRows
	}
	name := h.HtmlEscape(f.Name)
	sb.WriteString("<div class=\"hf-group\" data-group=\"" + name + "\" data-max=\"" + strconv.Itoa(limit) + "\">")
	sb.WriteString("<div class=\"hf-row\">")
	if f.Table != nil {
		for _, c := range f.Table.Columns {
			cell := name + ".0." + h.HtmlEscape(c.Key)
			title := h.HtmlEscape(cmpText(c.Label, c.Key))
			sb.WriteString("<div class=\"hf-cell\"><span class=\"hf-cell-label\" aria-hidden=\"true\">" + title + "</span>")
			switch columnType(c.Type) {
			case "one", "multiple":
				multiple := ""
				if columnType(c.Type) == "multiple" {
					multiple = " multiple"
				}
				sb.WriteString("<select name=\"" + cell + "\" aria-label=\"" + title + "\"" + multiple + ">")
				if multiple == "" {
					sb.WriteString("<option value=\"\"></option>")
				}
				for _, o := range c.Options {
					sb.WriteString("<option value=\"" + h.HtmlEscape(o) + "\">" + h.HtmlEscape(o) + "</option>")
				}
				sb.WriteString("</select>")
			case "number":
				sb.WriteString("<input type=\"number\" name=\"" + cell + "\" aria-label=\"" + title + "\" step=\"any\">")
			case "date":
				sb.WriteString("<input type=\"date\" name=\"" + cell + "\" aria-label=\"" + title + "\">")
			case "datetime":
				sb.WriteString("<input type=\"datetime-local\" name=\"" + cell + "\" aria-label=\"" + title + "\">")
			default:
				sb.WriteString("<input type=\"text\" name=\"" + cell + "\" aria-label=\"" + title + "\" maxlength=\"1000\">")
			}
			sb.WriteString("</div>")
		}
	}
	sb.WriteString("<button type=\"button\" class=\"hf-remove\" aria-label=\"Remove this row\" hidden>×</button></div></div>")
	sb.WriteString("<button type=\"button\" class=\"hf-add\">" + h.HtmlEscape(cmpText(f.AddLabel, "Add another")) + "</button>")
}
