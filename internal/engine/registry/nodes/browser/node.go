// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package browser is the browser_robot node: it works a website the way a
// person does, from a fixed list of steps or from a goal a language model
// works towards.
//
// What bounds a run is the node's configuration. It can only reach the
// websites the node lists, and everything it sends waits for a person unless
// the node opts out (requireApproval: false). A page is untrusted: what it
// says reaches a model only as delimited data, and whatever the model then
// asks for is still held to the same websites and the same approval.
package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/engine/registry/interfaces"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/browser"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
	"github.com/gsoultan/hermod/pkg/llm"
	"github.com/gsoultan/hermod/pkg/security/secrets"
)

// NodeType is the node's type in a workflow.
const NodeType = "browser_robot"

func init() {
	interfaces.RegisterNodeExecutor(NodeType, &Node{})
}

const (
	// ReportField is where the run's report goes on the message.
	ReportField = "browser_robot_run"
	// AnswerField is where a goal's answer goes.
	AnswerField = "browser_robot_answer"
	// PendingField shows a reviewer what an approval is for.
	PendingField = "browser_robot_pending"
	// stateField carries the held run inside the approval record. It is only
	// read back from an approval this node made; Execute strips it from
	// incoming messages, so a source cannot plant one.
	stateField = "_browser_robot_state"

	// BranchDone and BranchRejected are the node's outputs.
	BranchDone     = "done"
	BranchRejected = "rejected"
)

// page is the browser session a run works in. *browser.Session is the real one.
type page interface {
	Goto(ctx context.Context, url string) error
	Click(ctx context.Context, t browser.Target, wait time.Duration) error
	Fill(ctx context.Context, t browser.Target, value string, conceal bool, wait time.Duration) error
	Select(ctx context.Context, t browser.Target, option string, wait time.Duration) error
	Press(ctx context.Context, key string) error
	Wait(ctx context.Context, t browser.Target, wait time.Duration) error
	Read(ctx context.Context, t browser.Target, attribute string, wait time.Duration) (string, error)
	Table(ctx context.Context, t browser.Target, wait time.Duration) ([]map[string]any, error)
	Outline(ctx context.Context, maxControls, maxText int) (browser.Outline, error)
	Name(ctx context.Context, t browser.Target) string
	Where(ctx context.Context) (url, title string, err error)
	Screenshot(ctx context.Context) (string, error)
	HoldWrites(on bool)
	AcceptDialogs(on bool)
	TakeDialogs() []string
	Sent() int
	Close()
}

// browsers opens pages.
type browsers interface {
	// Available says why no page can be opened here, or nil.
	Available() error
	// Open waits for a free browser, and says how long that took.
	Open(ctx context.Context, opts browser.Options) (page, time.Duration, error)
}

// launched is the worker's own browser, found once.
type launched struct{ *browser.Launcher }

func (l launched) Open(ctx context.Context, opts browser.Options) (page, time.Duration, error) {
	s, err := l.Launcher.Open(ctx, opts)
	if err != nil {
		return nil, 0, err
	}
	return s, s.Waited, nil
}

var workerBrowser = sync.OnceValue(func() browsers { return launched{browser.NewLauncher(os.Getenv)} })

type providerFunc func(config map[string]any, msg hermod.Message) (llm.Provider, string, error)

// Node is the browser_robot executor.
type Node struct {
	// browsers opens pages; nil means the worker's own browser.
	browsers browsers
	// providerFor builds the model connection; nil means genai.ProviderFor.
	providerFor providerFunc
}

var _ interfaces.ApprovalResumer = (*Node)(nil)

func (n *Node) browser() browsers {
	if n.browsers != nil {
		return n.browsers
	}
	return workerBrowser()
}

// run is one robot working on one message.
type run struct {
	nctx       interfaces.NodeContext
	workflowID string
	node       *storage.WorkflowNode
	msg        hermod.Message
	cfg        config
	browsers   browsers
	page       page
	report     report
	secrets    scrubber

	// approved is set once a person has agreed to what this run sends.
	approved bool
	// sent is set from the moment the robot may have sent something, after
	// which running it again could send it twice.
	sent bool
	// filled is what was typed or chosen, for the person who reviews it.
	filled []filled

	goal *goalRun
}

// Execute implements interfaces.NodeExecutor.
func (n *Node) Execute(ctx context.Context, nctx interfaces.NodeContext, workflowID string, node *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error) {
	data := msg.DataRef()
	delete(data, stateField)
	delete(data, PendingField)

	r, err := n.newRun(nctx, workflowID, node, msg)
	if err != nil {
		return []hermod.Message{msg}, "", err
	}
	if sqlutil.Sandboxed(ctx) {
		return r.preview()
	}
	ctx, cancel := context.WithTimeout(genai.WithWorkflow(ctx, workflowID), r.cfg.timeout)
	defer cancel()
	return r.work(ctx)
}

func (n *Node) newRun(nctx interfaces.NodeContext, workflowID string, node *storage.WorkflowNode, msg hermod.Message) (*run, error) {
	cfg, err := parseConfig(node.Config)
	if err != nil {
		return nil, fmt.Errorf("browser_robot %s: %w", node.ID, err)
	}
	r := &run{
		nctx: nctx, workflowID: workflowID, node: node, msg: msg, cfg: cfg,
		browsers: n.browser(), report: report{Mode: cfg.mode},
	}
	if !cfg.goalMode() {
		return r, nil
	}
	providerFor := n.providerFor
	if providerFor == nil {
		providerFor = genai.ProviderFor
	}
	p, model, err := providerFor(node.Config, msg)
	if err != nil {
		return nil, fmt.Errorf("browser_robot %s: %w", node.ID, err)
	}
	r.goal = newGoalRun(r, p, model)
	return r, nil
}

// preview says what would run and opens no browser: a preview must change
// nothing, and a website cannot be rolled back.
func (r *run) preview() ([]hermod.Message, string, error) {
	if err := r.browsers.Available(); err != nil {
		return r.fail(err)
	}
	for i, s := range r.cfg.steps {
		switch s.Action {
		case actRead:
			r.msg.SetData(s.As, "(read when the robot runs)")
		case actTable:
			r.msg.SetData(s.As, []any{})
		}
		r.report.add(entry{Step: i + 1, Kind: kindStep, Action: s.Action, Title: s.title()})
	}
	if r.cfg.goalMode() {
		r.msg.SetData(AnswerField, "(answered when the robot runs)")
	}
	r.write(statusPreview, "")
	return []hermod.Message{r.msg}, BranchDone, nil
}

// work opens a browser and does what the node says.
func (r *run) work(ctx context.Context) ([]hermod.Message, string, error) {
	p, waited, err := r.browsers.Open(ctx, browser.Options{
		Hosts: r.cfg.hosts,
		// What a page sends over a socket cannot be told apart from what it
		// asks for, so a model that may not send yet gets none.
		NoSockets: r.cfg.goalMode() && r.cfg.approve,
	})
	if err != nil {
		return r.fail(r.explain(ctx, err))
	}
	defer p.Close()
	r.page = p
	if waited > time.Second {
		hermod.AddStepWait(ctx, waited, errors.New("every browser on this worker was busy"))
	}
	if r.cfg.startURL != "" {
		if err := r.do(ctx, step{Action: actGoto, URL: r.cfg.startURL, Wait: defaultWait}); err != nil {
			return r.stop(ctx, err)
		}
	}
	if r.goal != nil {
		return r.goal.work(ctx)
	}
	for i, s := range r.cfg.steps {
		if s.Submit && r.cfg.approve && !r.approved {
			return r.suspend(ctx, s, state{Step: i})
		}
		if err := r.do(ctx, s); err != nil {
			return r.stop(ctx, err)
		}
	}
	return r.succeed(ctx)
}

// do is one of the node's own steps: its tokens are filled in, it is done, and
// it is reported.
func (r *run) do(ctx context.Context, s step) error {
	a, err := r.resolve(s)
	if err != nil {
		r.report.add(entry{Step: r.next(), Kind: kindStep, Action: s.Action, Title: s.title(), Error: err.Error()})
		return fmt.Errorf("step %d (%s): %w", len(r.report.Entries), s.title(), err)
	}
	return r.act(ctx, a)
}

// action is a step with its tokens filled in.
type action struct {
	step
	// secret is set when the value came from a secret.
	secret bool
	// name is what the page calls the element, when that is known.
	name string
	// fixed is set when a step of the workflow chose the element. The page
	// chose the name, so the two are shown together.
	fixed bool
}

// resolve fills in a step's tokens from the record and the vhost's secrets.
func (r *run) resolve(s step) (action, error) {
	a := action{step: s}
	for _, f := range []struct {
		name  string
		value *string
		// empty is set when nothing at all is a reasonable value.
		empty bool
	}{{"web address", &a.URL, false}, {"text to look for", &a.Text, false}, {"value", &a.Value, s.Action == actFill}} {
		tmpl := *f.value
		if !strings.Contains(tmpl, "{{") {
			continue
		}
		*f.value = evaluator.ResolveTemplateMsg(tmpl, r.msg)
		refs := secrets.References(tmpl)
		if len(refs) > 0 {
			a.secret = true
			if *f.value == "" {
				return a, fmt.Errorf("%s %s has no value", refs[0].Kind, refs[0].Name)
			}
			// What is learned is each secret by itself as well: the value can
			// have other text around it.
			for _, ref := range refs {
				r.secrets.learn(evaluator.ResolveTemplateMsg(fmt.Sprintf("{{%s(%q)}}", ref.Kind, ref.Name), r.msg))
			}
			r.secrets.learn(*f.value)
		}
		// An empty text would make the step use the first element it finds,
		// whatever record that one belongs to.
		if strings.TrimSpace(*f.value) == "" && !f.empty {
			return a, fmt.Errorf("the %s is empty for this record (%s)", f.name, tmpl)
		}
	}
	return a, nil
}

// act does one action, takes a picture of what came of it, and reports it.
func (r *run) act(ctx context.Context, a action) error {
	start := time.Now()
	r.name(ctx, &a)
	e := entry{Step: r.next(), Kind: kindStep, Action: a.Action, Title: r.secrets.clean(a.title())}
	if a.Submit {
		r.sent = true
		r.page.AcceptDialogs(true)
		r.page.HoldWrites(false)
	}
	r.page.TakeDialogs()
	text, err := r.perform(ctx, a)
	if a.Submit {
		r.page.AcceptDialogs(false)
		r.page.HoldWrites(r.goal != nil && r.goal.holding)
	}
	e.Text = r.secrets.clean(text)
	if asked := r.page.TakeDialogs(); len(asked) > 0 {
		e.Text = strings.TrimSpace(e.Text + "\n" + r.secrets.clean(said(asked, a.Submit)))
	}
	err = r.secrets.cleanErr(r.explain(ctx, err))
	if err != nil {
		e.Error = err.Error()
	}
	if url, _, werr := r.page.Where(ctx); werr == nil {
		e.URL = r.secrets.clean(bare(url))
	}
	e.Ms = ms(start)
	r.report.add(e)
	if a.Action == actScreenshot || r.cfg.shots == shotsSteps || (err != nil && !held(err)) {
		r.picture(ctx, fmt.Sprintf("%d. %s", e.Step, e.Title))
	}
	if err != nil {
		return fmt.Errorf("step %d (%s): %w", e.Step, e.Title, err)
	}
	return nil
}

// name asks the page what it calls the element, so that a person reads
// "Customer" and not only a selector.
func (r *run) name(ctx context.Context, a *action) {
	if a.name != "" || !slices.Contains([]string{actClick, actFill, actSelect, actRead}, a.Action) {
		return
	}
	if n := r.page.Name(ctx, browser.Target{Selector: a.Selector, Text: a.Text}); n != "" {
		a.name, a.fixed = n, true
	}
}

// fill notes what was filled in, for the person who may be asked to approve it.
func (r *run) fill(ctx context.Context, a action) {
	// The field may have appeared only while the step waited for it.
	r.name(ctx, &a)
	r.filled = append(r.filled, filled{Field: a.field(), Value: a.shown()})
}

func (r *run) perform(ctx context.Context, a action) (string, error) {
	t := browser.Target{Selector: a.Selector, Text: a.Text}
	switch a.Action {
	case actGoto:
		return "", r.page.Goto(ctx, a.URL)
	case actClick:
		return "", r.page.Click(ctx, t, a.Wait)
	case actFill:
		if err := r.page.Fill(ctx, t, a.Value, a.secret, a.Wait); err != nil {
			return "", err
		}
		r.fill(ctx, a)
		return "", nil
	case actSelect:
		if err := r.page.Select(ctx, t, a.Value, a.Wait); err != nil {
			return "", err
		}
		r.fill(ctx, a)
		return "", nil
	case actPress:
		return "", r.page.Press(ctx, a.Key)
	case actWait:
		return "", r.page.Wait(ctx, t, a.Wait)
	case actRead:
		v, err := r.page.Read(ctx, t, a.Attribute, a.Wait)
		if err == nil {
			v = r.secrets.clean(v)
			r.msg.SetData(a.As, v)
		}
		return v, err
	case actTable:
		rows, err := r.page.Table(ctx, t, a.Wait)
		if err != nil {
			return "", err
		}
		list := make([]any, len(rows))
		for i, row := range rows {
			list[i] = r.secrets.cleanAny(row)
		}
		r.msg.SetData(a.As, list)
		return fmt.Sprintf("%d rows", len(rows)), nil
	case actScreenshot:
		return "", nil
	}
	return "", fmt.Errorf("unknown action %q", a.Action)
}

// picture keeps what the page shows with the step in the run history.
func (r *run) picture(ctx context.Context, label string) {
	if r.cfg.shots == shotsNone || !hermod.KeepsStepPictures(ctx) {
		return
	}
	if img := r.look(ctx); img != "" {
		hermod.AddStepPicture(ctx, hermod.Picture{Label: label, Image: img})
	}
}

// look is what the page shows, or nothing: a picture is never worth failing a
// run for. It outlives a run that ran out of time, which is when what the page
// shows matters most.
func (r *run) look(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	img, err := r.page.Screenshot(ctx)
	if err != nil {
		return ""
	}
	return img
}

// next is the number of the step about to be reported.
func (r *run) next() int {
	n := 1
	for _, e := range r.report.Entries {
		if e.Kind == kindStep {
			n++
		}
	}
	return n
}

// explain says in the robot's words why ctx ended, when that is what err is.
func (r *run) explain(ctx context.Context, err error) error {
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("the robot ran longer than its limit of %s: %w", r.cfg.timeout, err)
	}
	return err
}

func (r *run) write(status, problem string) {
	turns, usage := 0, llm.Usage{}
	if r.goal != nil {
		turns, usage = r.goal.st.Turns, r.goal.st.Usage
	}
	r.report.write(r.msg, status, turns, usage, problem)
}

func (r *run) succeed(ctx context.Context) ([]hermod.Message, string, error) {
	if r.cfg.shots == shotsLast {
		r.picture(ctx, "How the page looked at the end")
	}
	r.write(statusCompleted, "")
	return []hermod.Message{r.msg}, BranchDone, nil
}

// stop ends a run that met err while it worked. Once something may have been
// sent, the failure says so, and is not tried again.
func (r *run) stop(_ context.Context, err error) ([]hermod.Message, string, error) {
	if r.sent {
		err = hermod.OutcomeUnknown(err)
	}
	return r.fail(err)
}

// fail keeps the message, with the report so far, on the error path.
func (r *run) fail(err error) ([]hermod.Message, string, error) {
	err = r.secrets.cleanErr(err)
	r.write(statusFailed, err.Error())
	return []hermod.Message{r.msg}, "", fmt.Errorf("browser_robot %s: %w", r.node.ID, err)
}

// held reports whether err is a request kept back until someone approves it.
func held(err error) bool {
	b, ok := errors.AsType[*browser.BlockedError](err)
	return ok && b.Blocked.Held
}
