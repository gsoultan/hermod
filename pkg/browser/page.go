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

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gsoultan/hermod/pkg/browser/cdp"
)

//go:embed guard.js
var guardJS string

//go:embed page.js
var pageJS string

func guardScript(o Options) string {
	hosts, _ := json.Marshal(o.Hosts.patterns())
	sockets, _ := json.Marshal(o.NoSockets)
	return "(" + strings.TrimSpace(guardJS) + ")(" + string(hosts) + "," + string(sockets) + ");"
}

// Target says which element a step means: what Selector finds, CSS or
// "xpath/...", narrowed to the one showing Text when it is set.
type Target struct {
	Selector string
	Text     string
}

func (t Target) String() string {
	if t.Text == "" {
		return t.Selector
	}
	return fmt.Sprintf("%s showing %q", t.Selector, t.Text)
}

// Blocked requests and missing elements are what a run most often stops on,
// so each says what to change.

// BlockedError is an action that led to a request the run may not make.
type BlockedError struct{ Blocked Blocked }

func (e *BlockedError) Error() string {
	if e.Blocked.Held {
		return fmt.Sprintf("this would send data (%s %s), which needs approval", e.Blocked.Method, e.Blocked.URL)
	}
	return fmt.Sprintf("the page tried to open %s, which is not one of the websites this robot may open", e.Blocked.URL)
}

// Goto opens a web address and waits for the page to load.
func (s *Session) Goto(ctx context.Context, url string) error {
	if !s.opts.Hosts.AllowsURL(url) || strings.HasPrefix(url, "data:") || strings.HasPrefix(url, "blob:") {
		return &BlockedError{Blocked{Method: "GET", URL: withoutQuery(url), Page: true}}
	}
	s.TakeBlocked()
	var nav struct {
		Error string `json:"errorText"`
	}
	if err := s.conn.Call(ctx, s.page, "Page.navigate", object{"url": url}, &nav); err != nil {
		return err
	}
	// A redirect to a website off the list ends the navigation too, and the
	// reason is in the blocked list rather than in the error text.
	if err := s.blockedPage(); err != nil {
		return err
	}
	if nav.Error != "" {
		return fmt.Errorf("could not open %s: %s", withoutQuery(url), strings.TrimPrefix(nav.Error, "net::"))
	}
	if err := s.settle(ctx); err != nil {
		return err
	}
	return s.blockedPage()
}

// blockedPage is the refusal that kept the page where it was, if there was one.
func (s *Session) blockedPage() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range s.blocked {
		if b.Page {
			return &BlockedError{b}
		}
	}
	return nil
}

// found is what page.js find answers.
type found struct {
	Found    bool    `json:"found"`
	Name     string  `json:"name"`
	Tag      string  `json:"tag"`
	Type     string  `json:"type"`
	Disabled bool    `json:"disabled"`
	ReadOnly bool    `json:"readOnly"`
	Editable bool    `json:"editable"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Covered  string  `json:"covered"`
}

// locate waits for an element that is on the page, can be used and has
// nothing on top of it, for at most wait.
func (s *Session) locate(ctx context.Context, t Target, wait time.Duration) (found, error) {
	deadline := time.Now().Add(wait)
	var why string
	var last found
	for {
		var f found
		err := s.eval(ctx, &f, "find", t.Selector, t.Text)
		var bad *scriptError
		switch {
		case errors.As(err, &bad):
			return f, fmt.Errorf("%q is not a selector this page understands: %w", t.Selector, err)
		case err != nil:
			return f, err
		case !f.Found:
			why = "is not on the page"
		case f.Disabled:
			why = "is turned off"
		case f.Covered != "":
			why = "is covered by " + f.Covered
		case last.Found && last.X == f.X && last.Y == f.Y:
			return f, nil
		default:
			// Seen once: a second look at the same place means it stopped moving.
			why = "does not stay still"
		}
		last = f
		if time.Now().After(deadline) {
			return f, fmt.Errorf("%s %s (waited %s)", t, why, wait)
		}
		if err := s.pause(ctx); err != nil {
			return f, err
		}
	}
}

// Name is what the page calls an element, as a screen reader would say it, or
// nothing when the element is not there now. It does not wait for one.
func (s *Session) Name(ctx context.Context, t Target) string {
	var f found
	if err := s.eval(ctx, &f, "find", t.Selector, t.Text); err != nil {
		return ""
	}
	return f.Name
}

// Click clicks an element as a mouse would and waits for what that starts.
func (s *Session) Click(ctx context.Context, t Target, wait time.Duration) error {
	f, err := s.locate(ctx, t, wait)
	if err != nil {
		return err
	}
	s.TakeBlocked()
	for _, kind := range []string{"mouseMoved", "mousePressed", "mouseReleased"} {
		ev := object{"type": kind, "x": f.X, "y": f.Y}
		if kind != "mouseMoved" {
			ev["button"], ev["clickCount"] = "left", 1
		}
		if err := s.conn.Call(ctx, s.page, "Input.dispatchMouseEvent", ev, nil); err != nil {
			return err
		}
	}
	return s.after(ctx)
}

// after waits for an action to take effect and reports what it was refused.
func (s *Session) after(ctx context.Context) error {
	if err := s.settle(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range s.blocked {
		if b.Page || b.Held {
			return &BlockedError{b}
		}
	}
	return nil
}

// notTyped are the fields a browser gives a picker of their own.
var notTyped = []string{"date", "datetime-local", "month", "week", "time", "color", "range"}

// Fill replaces what a field holds with value. conceal draws it as dots, so
// that a secret does not show in a screenshot.
func (s *Session) Fill(ctx context.Context, t Target, value string, conceal bool, wait time.Duration) error {
	f, err := s.locate(ctx, t, wait)
	if err != nil {
		return err
	}
	if f.ReadOnly {
		return fmt.Errorf("%s cannot be changed: the page marks it read-only", t)
	}
	if slices.Contains(notTyped, f.Type) {
		var refused string
		if err := s.eval(ctx, &refused, "put", t.Selector, t.Text, value); err != nil {
			return err
		}
		if refused != "" {
			return fmt.Errorf("%s did not take the value: a %s field wants it like %s", t, f.Type, example(f.Type))
		}
		return s.after(ctx)
	}
	if f.Tag == "select" {
		return fmt.Errorf("%s is a list, not a field to type in: use a step that chooses from a list", t)
	}
	if !f.Editable && f.Tag != "input" && f.Tag != "textarea" {
		return fmt.Errorf("%s is a %s, not a field to type in", t, f.Tag)
	}
	s.TakeBlocked()
	if err := s.eval(ctx, nil, "focus", t.Selector, t.Text, conceal); err != nil {
		return err
	}
	if err := s.key(ctx, keys["Delete"]); err != nil {
		return err
	}
	if value != "" {
		if err := s.conn.Call(ctx, s.page, "Input.insertText", object{"text": value}, nil); err != nil {
			return err
		}
	}
	return s.after(ctx)
}

func example(kind string) string {
	switch kind {
	case "date":
		return "2026-01-31"
	case "datetime-local":
		return "2026-01-31T09:30"
	case "month":
		return "2026-01"
	case "week":
		return "2026-W05"
	case "time":
		return "09:30"
	case "color":
		return "#ff8800"
	}
	return "50"
}

// Select picks an option of a list by its value or the text it shows.
func (s *Session) Select(ctx context.Context, t Target, option string, wait time.Duration) error {
	if _, err := s.locate(ctx, t, wait); err != nil {
		return err
	}
	s.TakeBlocked()
	var r struct {
		Error   string   `json:"error"`
		Options []string `json:"options"`
	}
	if err := s.eval(ctx, &r, "choose", t.Selector, t.Text, option); err != nil {
		return err
	}
	switch r.Error {
	case "":
		return s.after(ctx)
	case "no option":
		return fmt.Errorf("%s has no option %q; it has %s", t, option, strings.Join(r.Options, ", "))
	}
	return fmt.Errorf("%s is %s", t, r.Error)
}

type keyDef struct {
	key, code string
	vk        int
	text      string
}

var keys = map[string]keyDef{
	"Enter":     {"Enter", "Enter", 13, "\r"},
	"Tab":       {"Tab", "Tab", 9, ""},
	"Escape":    {"Escape", "Escape", 27, ""},
	"Backspace": {"Backspace", "Backspace", 8, ""},
	"Delete":    {"Delete", "Delete", 46, ""},
	"ArrowUp":   {"ArrowUp", "ArrowUp", 38, ""},
	"ArrowDown": {"ArrowDown", "ArrowDown", 40, ""},
	"PageDown":  {"PageDown", "PageDown", 34, ""},
	"PageUp":    {"PageUp", "PageUp", 33, ""},
	"Space":     {" ", "Space", 32, " "},
}

// Keys are the names Press takes.
func Keys() []string {
	return []string{"Enter", "Tab", "Escape", "Backspace", "Delete", "ArrowUp", "ArrowDown", "PageUp", "PageDown", "Space"}
}

// Press presses one key in whatever has the focus.
func (s *Session) Press(ctx context.Context, name string) error {
	k, ok := keys[name]
	if !ok {
		return fmt.Errorf("%q is not a key this step knows; use one of %s", name, strings.Join(Keys(), ", "))
	}
	s.TakeBlocked()
	if err := s.key(ctx, k); err != nil {
		return err
	}
	return s.after(ctx)
}

func (s *Session) key(ctx context.Context, k keyDef) error {
	down := object{"type": "rawKeyDown", "key": k.key, "code": k.code, "windowsVirtualKeyCode": k.vk}
	if k.text != "" {
		down["type"], down["text"] = "keyDown", k.text
	}
	if err := s.conn.Call(ctx, s.page, "Input.dispatchKeyEvent", down, nil); err != nil {
		return err
	}
	return s.conn.Call(ctx, s.page, "Input.dispatchKeyEvent", object{
		"type": "keyUp", "key": k.key, "code": k.code, "windowsVirtualKeyCode": k.vk,
	}, nil)
}

// Wait waits for an element, or with no selector for text anywhere on the
// page.
func (s *Session) Wait(ctx context.Context, t Target, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	for {
		var ok bool
		var err error
		if t.Selector == "" {
			err = s.eval(ctx, &ok, "shows", t.Text)
		} else {
			var f found
			err = s.eval(ctx, &f, "find", t.Selector, t.Text)
			ok = f.Found
		}
		if err != nil || ok {
			return err
		}
		if time.Now().After(deadline) {
			if t.Selector == "" {
				return fmt.Errorf("the page never showed %q (waited %s)", t.Text, wait)
			}
			return fmt.Errorf("%s is not on the page (waited %s)", t, wait)
		}
		if err := s.pause(ctx); err != nil {
			return err
		}
	}
}

// Read returns what an element shows, what a field holds, or an attribute.
func (s *Session) Read(ctx context.Context, t Target, attribute string, wait time.Duration) (string, error) {
	if err := s.Wait(ctx, t, wait); err != nil {
		return "", err
	}
	var out *string
	if err := s.eval(ctx, &out, "read", t.Selector, t.Text, attribute); err != nil {
		return "", err
	}
	if out == nil {
		return "", fmt.Errorf("%s left the page while it was being read", t)
	}
	return *out, nil
}

// maxRows bounds one table read.
const maxRows = 1000

// Table reads a table as one object per row, keyed by its headings. It fails
// on a table longer than it can return, rather than return part of one.
func (s *Session) Table(ctx context.Context, t Target, wait time.Duration) ([]map[string]any, error) {
	if err := s.Wait(ctx, t, wait); err != nil {
		return nil, err
	}
	var out *struct {
		Total int              `json:"total"`
		Rows  []map[string]any `json:"rows"`
	}
	if err := s.eval(ctx, &out, "table", t.Selector, t.Text, maxRows); err != nil {
		return nil, err
	}
	if out == nil {
		return nil, fmt.Errorf("%s is not a table", t)
	}
	if out.Total > len(out.Rows) {
		return nil, fmt.Errorf("%s has %d rows, more than the %d this step reads; filter it on the website first", t, out.Total, maxRows)
	}
	return out.Rows, nil
}

// Control is something on the page that can be used.
type Control struct {
	Selector string   `json:"selector"`
	Kind     string   `json:"kind"`
	Name     string   `json:"name"`
	Value    string   `json:"value"`
	Options  []string `json:"options"`
	Checked  *bool    `json:"checked"`
	Disabled bool     `json:"disabled"`
}

// Outline is a page in words.
type Outline struct {
	URL      string    `json:"url"`
	Title    string    `json:"title"`
	Controls []Control `json:"controls"`
	// More is how many controls were left out.
	More int    `json:"more"`
	Text string `json:"text"`
}

// Outline describes the page being shown.
func (s *Session) Outline(ctx context.Context, maxControls, maxText int) (Outline, error) {
	var o Outline
	err := s.eval(ctx, &o, "outline", maxControls, maxText)
	return o, err
}

// Where is the address and title of the page being shown.
func (s *Session) Where(ctx context.Context) (url, title string, err error) {
	var w struct{ URL, Title string }
	err = s.eval(ctx, &w, "where")
	return w.URL, w.Title, err
}

// Screenshot is what the page shows now, as a JPEG data: URL.
func (s *Session) Screenshot(ctx context.Context) (string, error) {
	var shot struct {
		Data string `json:"data"`
	}
	if err := s.conn.Call(ctx, s.page, "Page.captureScreenshot", object{"format": "jpeg", "quality": 50}, &shot); err != nil {
		return "", err
	}
	if _, err := base64.StdEncoding.DecodeString(shot.Data); err != nil || shot.Data == "" {
		return "", errors.New("the browser gave no picture of the page")
	}
	return "data:image/jpeg;base64," + shot.Data, nil
}

// scriptError is page.js throwing, which a bad selector makes it do.
type scriptError struct{ text string }

func (e *scriptError) Error() string { return e.text }

// eval runs one function of page.js in a world apart from the page's own
// scripts. A page that navigates meanwhile takes that world with it, so the
// call is made again on the new page.
func (s *Session) eval(ctx context.Context, out any, fn string, args ...any) error {
	var err error
	for range 20 {
		if err = s.evalOnce(ctx, out, fn, args); err == nil {
			return nil
		}
		var refused *cdp.Error
		if !errors.As(err, &refused) {
			return err
		}
		if perr := s.pause(ctx); perr != nil {
			return perr
		}
	}
	return err
}

func (s *Session) evalOnce(ctx context.Context, out any, fn string, args []any) error {
	var world struct {
		ID int64 `json:"executionContextId"`
	}
	if err := s.conn.Call(ctx, s.page, "Page.createIsolatedWorld", object{"frameId": s.target, "worldName": "hermod"}, &world); err != nil {
		return err
	}
	if args == nil {
		args = []any{}
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	var r struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		Exception *struct {
			Text      string `json:"text"`
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := s.conn.Call(ctx, s.page, "Runtime.evaluate", object{
		"expression":    strings.TrimSpace(pageJS) + "." + fn + "(..." + string(raw) + ")",
		"contextId":     world.ID,
		"returnByValue": true,
	}, &r); err != nil {
		return err
	}
	if r.Exception != nil {
		text, _, _ := strings.Cut(r.Exception.Exception.Description, "\n")
		if text == "" {
			text = r.Exception.Text
		}
		return &scriptError{text}
	}
	if out == nil || len(r.Result.Value) == 0 {
		return nil
	}
	return json.Unmarshal(r.Result.Value, out)
}
