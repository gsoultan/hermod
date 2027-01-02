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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/llm"
)

// How a run ended, or where it stands.
const (
	statusCompleted = "completed"
	statusFailed    = "failed"
	statusRejected  = "rejected"
	statusWaiting   = "awaiting_approval"
	statusPreview   = "preview"
)

// Kinds of report entry.
const (
	kindStep      = "step"
	kindModel     = "model"
	kindRequested = "approval_requested"
	kindDecision  = "approval_decision"
)

const maxEntryText = 1024

// entry is one line of the report.
type entry struct {
	Step   int    `json:"step"`
	Kind   string `json:"kind"`
	Action string `json:"action,omitempty"`
	// Title is the action in words: Click "Save".
	Title string `json:"title,omitempty"`
	// Text is what came of it: what was read, what the model said, a remark.
	Text  string `json:"text,omitempty"`
	Error string `json:"error,omitempty"`
	URL   string `json:"url,omitempty"`
	Ms    int64  `json:"ms,omitempty"`
}

// report is what the robot did, put on the message for the run history.
type report struct {
	Mode    string  `json:"mode"`
	Entries []entry `json:"entries"`
}

func (r *report) add(e entry) {
	e.Title, e.Text, e.Error = clip(e.Title, maxEntryText), clip(e.Text, maxEntryText), clip(e.Error, maxEntryText)
	r.Entries = append(r.Entries, e)
}

// write puts the report on msg as plain JSON values.
func (r *report) write(msg hermod.Message, status string, turns int, usage llm.Usage, problem string) {
	view := map[string]any{"status": status, "mode": r.Mode, "entries": r.Entries}
	if r.Entries == nil {
		view["entries"] = []entry{}
	}
	if turns > 0 {
		view["turns"] = turns
		view["usage"] = map[string]any{"input_tokens": usage.InputTokens, "output_tokens": usage.OutputTokens}
	}
	if problem != "" {
		view["error"] = clip(problem, 2*maxEntryText)
	}
	raw, err := json.Marshal(view)
	if err != nil {
		return
	}
	var plain map[string]any
	if json.Unmarshal(raw, &plain) == nil {
		msg.SetData(ReportField, plain)
	}
}

// clip cuts s to at most n bytes on a rune boundary, marking the cut.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func ms(since time.Time) int64 { return time.Since(since).Milliseconds() }

// mask is what stands where a secret was.
const mask = "••••"

// minScrubbed is the shortest secret looked for in other text. A shorter one
// would be found everywhere and turn the text into dots.
const minScrubbed = 4

// scrubber takes the secrets a run has typed out of anything it reports.
type scrubber struct{ found []string }

func (s *scrubber) learn(secret string) {
	if len(strings.TrimSpace(secret)) >= minScrubbed {
		s.found = append(s.found, secret)
		// Longest first: one secret can hold another.
		slices.SortStableFunc(s.found, func(a, b string) int { return len(b) - len(a) })
	}
}

func (s *scrubber) clean(text string) string {
	for _, v := range s.found {
		text = strings.ReplaceAll(text, v, mask)
	}
	return text
}

// cleanAny is clean for what a page answered: text, or the rows of a table.
func (s *scrubber) cleanAny(v any) any {
	switch x := v.(type) {
	case string:
		return s.clean(x)
	case []any:
		for i := range x {
			x[i] = s.cleanAny(x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = s.cleanAny(x[k])
		}
	}
	return v
}

// cleanErr is err with the secrets taken out of its text, and still the same
// error to errors.Is.
func (s *scrubber) cleanErr(err error) error {
	if err == nil {
		return nil
	}
	text := s.clean(err.Error())
	if text == err.Error() {
		return err
	}
	return &cleaned{text: text, err: err}
}

type cleaned struct {
	text string
	err  error
}

func (c *cleaned) Error() string { return c.text }
func (c *cleaned) Unwrap() error { return c.err }
