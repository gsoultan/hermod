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
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/storage"
	sourceform "github.com/gsoultan/hermod/pkg/comm/source/form"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

type FormField struct {
	ID string `json:"id"`
	// Input fields
	Name            string   `json:"name"`
	Label           string   `json:"label"`
	Type            string   `json:"type"`
	Required        bool     `json:"required"`
	Options         []string `json:"options"`
	Placeholder     string   `json:"placeholder"`
	Help            string   `json:"help"`
	NumberKind      string   `json:"number_kind"`
	Render          string   `json:"render"`
	VerifyEmail     bool     `json:"verify_email"`
	RejectIfInvalid bool     `json:"reject_if_invalid"`
	Min             float64  `json:"min"`
	Max             float64  `json:"max"`
	Step            float64  `json:"step"`
	StartLabel      string   `json:"start_label"`
	MinLength       int      `json:"min_length"`
	MaxLength       int      `json:"max_length"`
	Rows            int      `json:"rows"`
	// Uploads (image and file fields)
	Accept    []string `json:"accept"` // MIME types; empty takes the type's defaults
	MaxSizeMB int      `json:"max_size_mb"`
	MaxFiles  int      `json:"max_files"`
	EndLabel  string   `json:"end_label"`
	// Layout metadata
	Section string `json:"section"`
	Width   string `json:"width"` // auto | half | full
	// Layout-only content
	Content string `json:"content"` // for heading/text_block
	Level   int    `json:"level"`   // 1..3 for heading
}

// HandleForm receives form submissions (JSON, x-www-form-urlencoded, or multipart)
func (h *FormHandler) RegisterFormRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/forms/{path...}", h.HandleForm)
	mux.HandleFunc("GET /api/forms/{path...}", h.HandleForm)
	// Public generated form page
	mux.HandleFunc("GET /forms/{path...}", h.ServeFormPage)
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

	sourceID, srcCfg := h.formSource(r, fullPath)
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

// formSource finds the form source served at a canonical path.
func (h *FormHandler) formSource(r *http.Request, fullPath string) (string, map[string]string) {
	sources, _, err := h.Storage.ListSources(r.Context(), storage.CommonFilter{})
	if err != nil {
		return "", nil
	}
	for _, src := range sources {
		if src.Type == "form" && sourceform.CanonicalPath(src.Config["path"]) == fullPath {
			return src.ID, src.Config
		}
	}
	return "", nil
}

// ServeFormPage renders a public HTML form for a configured form source path.
func (h *FormHandler) ServeFormPage(w http.ResponseWriter, r *http.Request) {
	path := r.PathValue("path")
	if !handlers.IsValidFormPath(path) {
		http.Error(w, "Invalid form path", http.StatusBadRequest)
		return
	}
	fullPath := sourceform.CanonicalPath(path)

	sourceID, cfg := h.formSource(r, fullPath)
	if sourceID == "" {
		http.NotFound(w, r)
		return
	}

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

	// The token that proves the form was sent from this page, and when it was
	// served. It travels in the form rather than in cookies, which a browser
	// withholds from a form embedded on another site.
	token := issueFormToken(sourceID, time.Now())

	var sb strings.Builder
	sb.WriteString("<!DOCTYPE html><html><head>")
	sb.WriteString("<title>" + h.HtmlEscape(title) + "</title>")
	sb.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">")
	sb.WriteString("<style>")
	sb.WriteString("body { font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, Helvetica, Arial, sans-serif; line-height: 1.5; color: #333; max-width: 600px; margin: 40px auto; padding: 0 20px; background: #f9f9f9; }")
	sb.WriteString(".card { background: white; padding: 30px; border-radius: 8px; box-shadow: 0 2px 10px rgba(0,0,0,0.05); }")
	sb.WriteString("h1 { margin-top: 0; font-size: 24px; }")
	sb.WriteString(".desc { color: #666; margin-bottom: 25px; }")
	sb.WriteString(".field { margin-bottom: 20px; }")
	sb.WriteString("label { display: block; margin-bottom: 5px; font-weight: 500; font-size: 14px; }")
	sb.WriteString("input[type=text], input[type=email], input[type=number], input[type=date], textarea, select { width: 100%; padding: 10px; border: 1px solid #ddd; border-radius: 4px; box-sizing: border-box; font-size: 16px; }")
	sb.WriteString("textarea { min-height: 100px; resize: vertical; font-family: inherit; line-height: 1.5; }")
	sb.WriteString("button { background: #007bff; color: white; border: none; padding: 12px 20px; border-radius: 4px; cursor: pointer; font-size: 16px; font-weight: 600; width: 100%; }")
	sb.WriteString("button:hover { background: #0056b3; }")
	sb.WriteString(".help { font-size: 12px; color: #888; margin-top: 4px; }")
	sb.WriteString(".row { display: flex; gap: 15px; } .row > div { flex: 1; }")
	sb.WriteString("</style></head><body><div class=\"card\">")
	sb.WriteString("<h1>" + h.HtmlEscape(title) + "</h1>")
	if description != "" {
		sb.WriteString("<p class=\"desc\">" + h.HtmlEscape(description) + "</p>")
	}
	sb.WriteString("<form method=\"POST\" action=\"" + h.HtmlEscape(fullPath) + "\" enctype=\"multipart/form-data\">")
	sb.WriteString("<input type=\"hidden\" name=\"hf_token\" value=\"" + h.HtmlEscape(token) + "\">")
	// Honeypot: a text box people never see or reach, which form-filling bots
	// fill in. A hidden input is skipped by most of them.
	sb.WriteString("<div aria-hidden=\"true\" style=\"position:absolute;left:-10000px;top:auto;width:1px;height:1px;overflow:hidden\"><label>Leave this empty<input type=\"text\" name=\"website\" value=\"\" tabindex=\"-1\" autocomplete=\"off\"></label></div>")
	for _, k := range paramKeys(cfg["form_param_keys"]) {
		if v := r.URL.Query().Get(k); v != "" {
			sb.WriteString("<input type=\"hidden\" name=\"" + h.HtmlEscape(k) + "\" value=\"" + h.HtmlEscape(v) + "\">")
		}
	}

	for _, f := range fields {
		sb.WriteString(h.RenderField(f))
	}

	submitLabel := cfg["submit_label"]
	if submitLabel == "" {
		submitLabel = "Submit"
	}
	// The captcha the server checks when a secret is set, drawn only when the
	// site key that goes with it is set too.
	captcha := cfg["turnstile_secret"] != "" && cfg["turnstile_site_key"] != ""
	if captcha {
		sb.WriteString("<div class=\"cf-turnstile\" data-sitekey=\"" + h.HtmlEscape(cfg["turnstile_site_key"]) + "\"></div>")
		sb.WriteString("<script src=\"" + turnstileOrigin + "/turnstile/v0/api.js\" async defer></script>")
	}
	sb.WriteString("<div style=\"margin-top:30px;\"><button type=\"submit\">" + h.HtmlEscape(submitLabel) + "</button></div>")
	sb.WriteString("</form></div></body></html>")

	setPageSecurityHeaders(w, captcha)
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
		star = " *"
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
	colClass := "col-12"
	if strings.EqualFold(f.Width, "half") {
		colClass = "col-6"
	}
	var sb strings.Builder
	sb.WriteString("<div class=\"field " + colClass + "\">")
	sb.WriteString("<label for=\"" + h.HtmlEscape(f.Name) + "\">" + h.HtmlEscape(label) + star + "</label>")
	switch strings.ToLower(f.Type) {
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
		sb.WriteString("<select multiple id=\"" + h.HtmlEscape(f.Name) + "\" name=\"" + h.HtmlEscape(f.Name) + "\"" + requiredAttr + ">")
		for _, opt := range f.Options {
			sb.WriteString("<option value=\"" + h.HtmlEscape(opt) + "\">" + h.HtmlEscape(opt) + "</option>")
		}
		sb.WriteString("</select>")
	case "one":
		if f.Render == "radio" {
			for _, opt := range f.Options {
				sb.WriteString("<label style=\"display:flex;gap:8px;align-items:center;margin:6px 0;\"><input type=\"radio\" name=\"" + h.HtmlEscape(f.Name) + "\" value=\"" + h.HtmlEscape(opt) + "\"" + requiredAttr + ">" + h.HtmlEscape(opt) + "</label>")
			}
		} else {
			sb.WriteString("<select id=\"" + h.HtmlEscape(f.Name) + "\" name=\"" + h.HtmlEscape(f.Name) + "\"" + requiredAttr + ">")
			sb.WriteString("<option value=\"\" disabled selected>Select…</option>")
			for _, opt := range f.Options {
				sb.WriteString("<option value=\"" + h.HtmlEscape(opt) + "\">" + h.HtmlEscape(opt) + "</option>")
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
