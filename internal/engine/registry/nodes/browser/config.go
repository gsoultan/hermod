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
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gsoultan/hermod/internal/storage/nodeclean"
	"github.com/gsoultan/hermod/pkg/browser"
	"github.com/gsoultan/hermod/pkg/comm/transformer/core"
	"github.com/gsoultan/hermod/pkg/security/secrets"
)

// Modes.
const (
	ModeSteps = "steps"
	ModeGoal  = "goal"
)

// What a step can do.
const (
	actGoto       = "goto"
	actClick      = "click"
	actFill       = "fill"
	actSelect     = "select"
	actPress      = "press"
	actWait       = "wait"
	actRead       = "read"
	actTable      = "read_table"
	actScreenshot = "screenshot"
)

// Actions are the step actions in the order a form offers them.
func Actions() []string {
	return []string{actGoto, actClick, actFill, actSelect, actPress, actWait, actRead, actTable, actScreenshot}
}

// submits are the actions that can send something.
var submits = []string{actClick, actPress, actSelect}

// Which moments the run history keeps a picture of.
const (
	shotsSteps = "steps"
	shotsLast  = "last"
	shotsNone  = "none"
)

// Limits. Each has a default and a ceiling the node cannot raise.
const (
	maxConfigSteps        = 100
	defaultMaxTurns       = 15
	hardMaxTurns          = 40
	defaultMaxTotalTokens = 150_000
	hardMaxTotalTokens    = 1_000_000
	defaultStepsTimeout   = 2 * time.Minute
	defaultGoalTimeout    = 5 * time.Minute
	hardTimeout           = 15 * time.Minute
	defaultWait           = 15 * time.Second
	hardWait              = 2 * time.Minute
)

// step is one thing to do, as the node's settings hold it: Text, Value and URL
// may still have tokens in them. A selector never does: what a robot clicks is
// the workflow's choice, not the record's.
type step struct {
	Action    string
	Selector  string
	Text      string
	Value     string
	URL       string
	Key       string
	As        string
	Attribute string
	Submit    bool
	Wait      time.Duration
}

type config struct {
	mode           string
	hosts          browser.Hosts
	startURL       string
	steps          []step
	goal           string
	maxTurns       int
	maxTotalTokens int64
	maxTokens      int
	temperature    *float64
	// approve holds what the robot sends until a person agrees. It defaults
	// to true and is false only when the node says so explicitly.
	approve bool
	shots   string
	timeout time.Duration
	// print marks the settings that decide what the robot does, so that an
	// approval given for one version of them cannot be used for another.
	print string
}

func (c config) goalMode() bool { return c.mode == ModeGoal }

func parseConfig(raw map[string]any) (config, error) {
	text := func(key string) string { return strings.TrimSpace(core.GetConfigString(raw, key)) }
	c := config{
		mode:     text("mode"),
		startURL: text("startUrl"),
		goal:     text("goal"),
		shots:    text("screenshots"),
		approve:  raw["requireApproval"] != false && raw["requireApproval"] != "false",
	}
	if c.mode == "" {
		c.mode = ModeSteps
	}
	if c.mode != ModeSteps && c.mode != ModeGoal {
		return c, fmt.Errorf("mode is %q; it can be %s or %s", c.mode, ModeSteps, ModeGoal)
	}
	if c.shots == "" {
		c.shots = shotsSteps
	}
	if !slices.Contains([]string{shotsSteps, shotsLast, shotsNone}, c.shots) {
		return c, fmt.Errorf("screenshots is %q; it can be %s, %s or %s", c.shots, shotsSteps, shotsLast, shotsNone)
	}
	hosts, err := browser.ParseHosts(hostList(raw["allowedHosts"]))
	if err != nil {
		return c, fmt.Errorf("allowed websites: %w", err)
	}
	if len(hosts) == 0 {
		return c, errors.New("list at least one website the robot may open")
	}
	c.hosts = hosts
	if c.steps, err = parseSteps(raw["steps"]); err != nil {
		return c, err
	}
	if err := c.checkMode(); err != nil {
		return c, err
	}
	c.maxTurns = int(bounded(raw["maxSteps"], defaultMaxTurns, hardMaxTurns))
	c.maxTotalTokens = bounded(raw["maxTotalTokens"], defaultMaxTotalTokens, hardMaxTotalTokens)
	c.maxTokens = int(bounded(raw["maxTokens"], 0, hardMaxTotalTokens))
	if t, ok := number(raw["temperature"]); ok {
		c.temperature = &t
	}
	c.timeout = defaultStepsTimeout
	if c.goalMode() {
		c.timeout = defaultGoalTimeout
	}
	if d, ok := duration(raw["timeout"]); ok {
		c.timeout = min(d, hardTimeout)
	}
	c.print = fingerprint(c)
	return c, nil
}

// checkMode checks what each mode cannot do without.
func (c config) checkMode() error {
	if c.goalMode() {
		if c.goal == "" {
			return errors.New("a goal is required")
		}
		if c.startURL == "" {
			return errors.New("the page to start on is required")
		}
		if i := slices.IndexFunc(c.steps, func(s step) bool { return s.Submit }); i >= 0 {
			return fmt.Errorf("sign-in step %d is marked as the one that submits: sign-in steps run before the model starts and are never held for approval", i+1)
		}
		return nil
	}
	if len(c.steps) == 0 {
		return errors.New("add at least one step")
	}
	if c.startURL == "" && c.steps[0].Action != actGoto {
		return errors.New("the robot has no page to start on: fill in the start page, or make the first step one that opens a page")
	}
	return nil
}

func hostList(v any) []string {
	switch l := v.(type) {
	case string:
		return strings.FieldsFunc(l, func(r rune) bool { return strings.ContainsRune(", \t\r\n", r) })
	case []string:
		return l
	case []any:
		return core.GetConfigStringSlice(map[string]any{"v": l}, "v")
	}
	return nil
}

// parseSteps reads the steps, given as a list or as its JSON text.
func parseSteps(raw any) ([]step, error) {
	if s, ok := raw.(string); ok {
		raw = nil
		if strings.TrimSpace(s) != "" {
			if err := json.Unmarshal([]byte(s), &raw); err != nil {
				return nil, fmt.Errorf("steps is not valid JSON: %w", err)
			}
		}
	}
	items, ok := raw.([]any)
	if !ok && raw != nil {
		return nil, errors.New("steps is not a list")
	}
	if len(items) > maxConfigSteps {
		return nil, fmt.Errorf("%d steps are more than the %d a robot takes", len(items), maxConfigSteps)
	}
	out := make([]step, 0, len(items))
	for i, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("step %d is not an object", i+1)
		}
		s, err := parseStep(m)
		if err != nil {
			return nil, fmt.Errorf("step %d: %w", i+1, err)
		}
		out = append(out, s)
	}
	return out, nil
}

func parseStep(m map[string]any) (step, error) {
	text := func(key string) string { return strings.TrimSpace(core.GetConfigString(m, key)) }
	s := step{
		Action: text("action"), Selector: text("selector"), Text: text("text"), URL: text("url"),
		Key: text("key"), As: text("as"), Attribute: text("attribute"),
		// Spaces around a value can be meant.
		Value:  core.GetConfigString(m, "value"),
		Submit: m["submit"] == true, Wait: defaultWait,
	}
	if d, ok := duration(m["timeout"]); ok {
		s.Wait = min(d, hardWait)
	}
	if !slices.Contains(Actions(), s.Action) {
		return s, fmt.Errorf("action is %q; it can be %s", s.Action, strings.Join(Actions(), ", "))
	}
	if s.Submit && !slices.Contains(submits, s.Action) {
		return s, fmt.Errorf("a %s step cannot be the one that submits; mark the click that sends the form", s.Action)
	}
	if strings.Contains(s.Selector, "{{") {
		return s, errors.New("a selector cannot use record fields; use one that fits every record, and put the field in the text it must show")
	}
	return s, s.check()
}

// check says what the step's action still needs.
func (s step) check() error {
	switch s.Action {
	case actGoto:
		if s.URL == "" {
			return errors.New("the web address to open is missing")
		}
	case actClick, actFill, actSelect, actTable, actRead:
		if s.Selector == "" {
			return errors.New("the element to use is missing")
		}
		if s.Action == actSelect && s.Value == "" {
			return errors.New("the option to choose is missing")
		}
		return s.checkField()
	case actPress:
		if !slices.Contains(browser.Keys(), s.Key) {
			return fmt.Errorf("the key is %q; it can be %s", s.Key, strings.Join(browser.Keys(), ", "))
		}
	case actWait:
		if s.Selector == "" && s.Text == "" {
			return errors.New("say what to wait for: an element, or text on the page")
		}
	}
	return nil
}

// checkField says what is wrong with the field a step saves what it reads in.
func (s step) checkField() error {
	if (s.Action == actTable || s.Action == actRead) && s.As == "" {
		return errors.New("the field to save what is read in is missing")
	}
	if s.As != "" && (strings.HasPrefix(s.As, "_") || s.As == ReportField || s.As == AnswerField) {
		return fmt.Errorf("%q is a field Hermod uses itself; save it under another name", s.As)
	}
	return nil
}

// fingerprint is the settings that decide what the robot does.
func fingerprint(c config) string {
	hosts := make([]string, 0, len(c.hosts))
	for _, h := range c.hosts {
		hosts = append(hosts, fmt.Sprint(h))
	}
	b, _ := json.Marshal([]any{c.mode, hosts, c.startURL, c.goal, c.steps})
	return digest(b)
}

// bounded reads a positive number setting, falling back to def and never
// exceeding ceiling.
func bounded(v any, def, ceiling int64) int64 {
	f, ok := number(v)
	if !ok || f < 1 {
		return def
	}
	return int64(min(f, float64(ceiling)))
}

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil
	}
	return 0, false
}

// duration reads "90s", "2m", or a number of seconds.
func duration(v any) (time.Duration, bool) {
	if f, ok := number(v); ok {
		if !(f > 0) {
			return 0, false
		}
		return time.Duration(min(f, hardTimeout.Seconds()) * float64(time.Second)), true
	}
	s, _ := v.(string)
	d, err := time.ParseDuration(strings.TrimSpace(s))
	return d, err == nil && d > 0
}

// Problem is something about a node's settings worth telling its author.
type Problem struct {
	// Blocks is set when the robot cannot run like this.
	Blocks  bool
	Message string
}

// Check reads a node's settings as the editor does, before anything runs.
func Check(raw map[string]any) []Problem {
	c, err := parseConfig(raw)
	if err != nil {
		return []Problem{{Blocks: true, Message: err.Error()}}
	}
	var out []Problem
	warn := func(format string, args ...any) { out = append(out, Problem{Message: fmt.Sprintf(format, args...)}) }
	block := func(format string, args ...any) {
		out = append(out, Problem{Blocks: true, Message: fmt.Sprintf(format, args...)})
	}
	if c.goalMode() && len(secrets.References(c.goal)) > 0 {
		block("the goal uses a secret, which would be sent to the model; use it in a sign-in step instead")
	}
	c.checkAddress(block, "the start page", c.startURL)
	for i, s := range c.steps {
		if s.Action == actGoto {
			c.checkAddress(block, fmt.Sprintf("step %d", i+1), s.URL)
		}
		if s.typesPassword() {
			warn("step %d types a password written in the step; keep it in the vhost's secrets and use {{secret.NAME}}", i+1)
		}
	}
	sends := slices.ContainsFunc(c.steps, func(s step) bool { return s.Submit })
	switch {
	case !c.approve && (c.goalMode() || sends):
		warn("the robot submits without asking anyone first")
	case c.approve && !c.goalMode() && !sends:
		warn("no step is marked as the one that submits, so the robot never asks for approval; mark it if a step sends something")
	}
	return out
}

// typesPassword reports a password written in the step itself.
func (s step) typesPassword() bool {
	return s.Value != "" && !strings.Contains(s.Value, "{{") &&
		nodeclean.TypesPassword(map[string]any{"action": s.Action, "selector": s.Selector, "text": s.Text})
}

// checkAddress reports a fixed address the robot would refuse to open.
func (c config) checkAddress(block func(string, ...any), where, raw string) {
	if raw == "" || strings.Contains(raw, "{{") {
		return
	}
	if u, err := url.Parse(raw); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		block("%s opens %q, which is not a web address; start it with https://", where, raw)
		return
	}
	if !c.hosts.AllowsURL(raw) {
		block("%s opens %s, which is not one of the allowed websites", where, raw)
	}
}
