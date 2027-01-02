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
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/engine/registry/interfaces"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/browser"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
	"github.com/gsoultan/hermod/pkg/llm"
)

// fakePage is a website with one form. It keeps what was done to it, in
// order, and refuses to send while writes are held, as the browser does.
type fakePage struct {
	log      []string
	holding  bool
	dialogs  bool
	sent     int
	closed   bool
	controls []browser.Control
	text     string
	url      string
	reads    map[string]string
	rows     []map[string]any
	asked    []string
	// sends are the selectors whose click sends the form.
	sends map[string]bool
	// fails answers an action on a selector with an error.
	fails map[string]error
	// names are what the page calls its elements.
	names map[string]string
}

func newFakePage() *fakePage {
	return &fakePage{
		url:  "https://erp.example.com/new?session=abc",
		text: "New order",
		controls: []browser.Control{
			{Selector: "#customer", Kind: "text", Name: "Customer"},
			{Selector: "#save", Kind: "button", Name: "Save"},
			{Selector: "#next", Kind: "link", Name: "Next"},
		},
		reads: map[string]string{"#number": "SO-77"},
		sends: map[string]bool{"#save": true},
		fails: map[string]error{},
	}
}

func (p *fakePage) did(format string, args ...any) {
	p.log = append(p.log, fmt.Sprintf(format, args...))
}

func (p *fakePage) Goto(_ context.Context, url string) error {
	p.did("goto %s", url)
	return p.fails[url]
}

func (p *fakePage) Click(_ context.Context, t browser.Target, _ time.Duration) error {
	p.did("click %s", t)
	if p.sends[t.Selector] {
		if p.holding {
			return &browser.BlockedError{Blocked: browser.Blocked{Method: "POST", URL: "https://erp.example.com/save", Held: true}}
		}
		p.sent++
		p.did("SENT dialogs=%v", p.dialogs)
	}
	return p.fails[t.Selector]
}

func (p *fakePage) Fill(_ context.Context, t browser.Target, value string, conceal bool, _ time.Duration) error {
	p.did("fill %s=%s conceal=%v", t, value, conceal)
	return p.fails[t.Selector]
}

func (p *fakePage) Select(_ context.Context, t browser.Target, option string, _ time.Duration) error {
	p.did("select %s=%s", t, option)
	return p.fails[t.Selector]
}

func (p *fakePage) Press(_ context.Context, key string) error { p.did("press %s", key); return nil }

func (p *fakePage) Wait(_ context.Context, t browser.Target, _ time.Duration) error {
	p.did("wait %s", t)
	return nil
}

func (p *fakePage) Read(_ context.Context, t browser.Target, _ string, _ time.Duration) (string, error) {
	p.did("read %s", t)
	return p.reads[t.Selector], p.fails[t.Selector]
}

func (p *fakePage) Table(context.Context, browser.Target, time.Duration) ([]map[string]any, error) {
	p.did("table")
	return p.rows, nil
}

func (p *fakePage) Outline(context.Context, int, int) (browser.Outline, error) {
	return browser.Outline{URL: p.url, Title: "ERP", Controls: p.controls, Text: p.text}, nil
}

func (p *fakePage) Name(_ context.Context, t browser.Target) string { return p.names[t.Selector] }
func (p *fakePage) Where(context.Context) (string, string, error)   { return p.url, "ERP", nil }
func (p *fakePage) Screenshot(context.Context) (string, error) {
	return "data:image/jpeg;base64,AAAA", nil
}
func (p *fakePage) HoldWrites(on bool)    { p.holding = on }
func (p *fakePage) AcceptDialogs(on bool) { p.dialogs = on }
func (p *fakePage) TakeDialogs() []string { a := p.asked; p.asked = nil; return a }
func (p *fakePage) Sent() int             { return p.sent }
func (p *fakePage) Close()                { p.closed = true }

// fakeBrowsers opens one fresh fakePage per run.
type fakeBrowsers struct {
	missing error
	waited  time.Duration
	setup   func(*fakePage)
	pages   []*fakePage
	opts    []browser.Options
}

func (b *fakeBrowsers) Available() error { return b.missing }

func (b *fakeBrowsers) Open(_ context.Context, o browser.Options) (page, time.Duration, error) {
	if b.missing != nil {
		return nil, 0, b.missing
	}
	p := newFakePage()
	if b.setup != nil {
		b.setup(p)
	}
	b.pages, b.opts = append(b.pages, p), append(b.opts, o)
	return p, b.waited, nil
}

// log is what every page saw, run by run.
func (b *fakeBrowsers) last() *fakePage { return b.pages[len(b.pages)-1] }

// fakeModel answers each Chat with the next scripted turn.
type fakeModel struct {
	turns []llm.ChatResponse
	reqs  []llm.ChatRequest
}

func (m *fakeModel) Name() string { return "fake" }

func (m *fakeModel) Chat(_ context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	// The conversation is edited in place as it goes on; keep it as it was.
	raw, _ := json.Marshal(req.Messages)
	req.Messages = nil
	_ = json.Unmarshal(raw, &req.Messages)
	m.reqs = append(m.reqs, req)
	if len(m.turns) == 0 {
		return llm.ChatResponse{}, errors.New("fakeModel: no more turns")
	}
	t := m.turns[0]
	m.turns = m.turns[1:]
	return t, nil
}

// seen is everything the model was ever sent.
func (m *fakeModel) seen() string {
	raw, _ := json.Marshal(m.reqs)
	return string(raw)
}

// lastResult is the newest tool result the model was given.
func (m *fakeModel) lastResult() llm.ToolResult {
	msgs := m.reqs[len(m.reqs)-1].Messages
	last := msgs[len(msgs)-1]
	if len(last.ToolResults) == 0 {
		return llm.ToolResult{}
	}
	return last.ToolResults[0]
}

func use(tool, args string) llm.ChatResponse {
	return llm.ChatResponse{
		ToolCalls:  []llm.ToolCall{{ID: "c-" + tool, Name: tool, Input: json.RawMessage(args)}},
		StopReason: llm.StopToolUse, Usage: llm.Usage{InputTokens: 100, OutputTokens: 10},
	}
}

type fakeStore struct {
	interfaces.RegistryStorage
	approvals []storage.Approval
}

func (s *fakeStore) CreateApproval(_ context.Context, a storage.Approval) error {
	s.approvals = append(s.approvals, a)
	return nil
}

type fakeContext struct {
	interfaces.NodeContext
	store *fakeStore
}

func (c *fakeContext) Storage() interfaces.RegistryStorage         { return c.store }
func (c *fakeContext) BroadcastLog(string, string, string, string) {}

// bench is a node with everything it touches faked.
type bench struct {
	t        *testing.T
	browsers *fakeBrowsers
	model    *fakeModel
	store    *fakeStore
	node     *Node
	config   *storage.WorkflowNode
}

func newBench(t *testing.T, config map[string]any, turns ...llm.ChatResponse) *bench {
	t.Helper()
	b := &bench{t: t, browsers: &fakeBrowsers{}, model: &fakeModel{turns: turns}, store: &fakeStore{}}
	b.node = &Node{browsers: b.browsers, providerFor: func(map[string]any, hermod.Message) (llm.Provider, string, error) {
		return b.model, "fake-model", nil
	}}
	full := map[string]any{"allowedHosts": []any{"erp.example.com"}}
	maps.Copy(full, config)
	b.config = &storage.WorkflowNode{ID: "robot-1", Type: NodeType, Config: full}
	return b
}

// stepsConfig is the order form filled in from a record and saved.
func stepsConfig(extra map[string]any) map[string]any {
	c := map[string]any{
		"startUrl": "https://erp.example.com/login",
		"steps": []any{
			map[string]any{"action": "fill", "selector": "#password", "value": `{{secret("ERP_PASSWORD")}}`},
			map[string]any{"action": "goto", "url": "https://erp.example.com/new?customer={{.customer}}"},
			map[string]any{"action": "fill", "selector": "#customer", "value": "{{.customer}}"},
			map[string]any{"action": "click", "selector": "#save", "submit": true},
			map[string]any{"action": "read", "selector": "#number", "as": "order_number"},
		},
	}
	maps.Copy(c, extra)
	return c
}

func goalConfig(extra map[string]any) map[string]any {
	c := map[string]any{"mode": "goal", "goal": "Create the order.", "startUrl": "https://erp.example.com/new"}
	maps.Copy(c, extra)
	return c
}

func record(t *testing.T, data map[string]any) hermod.Message {
	t.Helper()
	m := message.AcquireMessage()
	m.SetID("msg-1")
	for k, v := range data {
		m.SetData(k, v)
	}
	t.Cleanup(m.Release)
	return m
}

func (b *bench) run(ctx context.Context, msg hermod.Message) ([]hermod.Message, string, error) {
	return b.node.Execute(ctx, &fakeContext{store: b.store}, "wf-1", b.config, msg)
}

// decide answers the newest approval, as the registry does: the message comes
// back with everything the approval holds.
func (b *bench) decide(ctx context.Context, decision, notes string) ([]hermod.Message, string, error) {
	b.t.Helper()
	if len(b.store.approvals) == 0 {
		b.t.Fatal("nothing was asked for approval")
	}
	// Through JSON, as a database keeps it.
	raw, _ := json.Marshal(b.store.approvals[len(b.store.approvals)-1])
	var app storage.Approval
	if err := json.Unmarshal(raw, &app); err != nil {
		b.t.Fatal(err)
	}
	app.Notes = notes
	return b.node.ResumeApproval(ctx, &fakeContext{store: b.store}, "wf-1", b.config, record(b.t, app.Data), app, decision)
}

func reportOf(msg hermod.Message) map[string]any {
	r, _ := msg.Data()[ReportField].(map[string]any)
	return r
}

// everything is all a run leaves behind, to look for what must not be there.
func (b *bench) everything(msg hermod.Message, err error) string {
	raw, _ := json.Marshal([]any{msg.Data(), b.store.approvals, fmt.Sprint(err)})
	return string(raw) + b.model.seen()
}

type fakeSecrets map[string]string

func (s fakeSecrets) Get(_ context.Context, name string) (string, error) { return s[name], nil }

func withSecrets(t *testing.T, values map[string]string) {
	t.Helper()
	evaluator.SetSecretSource(fakeSecrets(values))
	t.Cleanup(func() { evaluator.SetSecretSource(nil) })
}

func wantLog(t *testing.T, p *fakePage, want ...string) {
	t.Helper()
	if got := strings.Join(p.log, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("the page saw:\n%s\n\nwant:\n%s", got, strings.Join(want, "\n"))
	}
}
