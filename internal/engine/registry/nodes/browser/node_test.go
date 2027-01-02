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
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

const password = "hunter2-very-secret"

// The steps run in order with the record's values, stop before the one that
// submits, and ask a person. Approving starts again, repeats them and submits.
func TestStepsWaitForApprovalThenRepeatAndSubmit(t *testing.T) {
	withSecrets(t, map[string]string{"ERP_PASSWORD": password})
	b := newBench(t, stepsConfig(nil))
	msg := record(t, map[string]any{"customer": "Acme"})

	out, branch, err := b.run(t.Context(), msg)
	if err != nil || len(out) != 0 || branch != "pending" {
		t.Fatalf("out=%d branch=%q err=%v", len(out), branch, err)
	}
	before := []string{
		"goto https://erp.example.com/login",
		"fill #password=" + password + " conceal=true",
		"goto https://erp.example.com/new?customer=Acme",
		"fill #customer=Acme conceal=false",
	}
	wantLog(t, b.browsers.last(), before...)
	if !b.browsers.last().closed {
		t.Error("the browser stayed open while the run waits")
	}
	if got := reportOf(msg)["status"]; got != statusWaiting {
		t.Errorf("status = %v", got)
	}
	pending, _ := b.store.approvals[0].Data[PendingField].(map[string]any)
	if pending["action"] != "Click #save" || pending["url"] != "https://erp.example.com/new" || pending["picture"] == nil {
		t.Errorf("the reviewer is shown %v", pending)
	}
	if raw, _ := json.Marshal(pending["filled"]); string(raw) != `[{"field":"#password","value":"••••"},{"field":"#customer","value":"Acme"}]` {
		t.Errorf("the reviewer is shown %s", raw)
	}

	out, branch, err = b.decide(t.Context(), "approved", "")
	if err != nil || len(out) != 1 || branch != BranchDone {
		t.Fatalf("out=%d branch=%q err=%v", len(out), branch, err)
	}
	wantLog(t, b.browsers.last(), append(before, "click #save", "SENT dialogs=true", "read #number")...)
	data := out[0].Data()
	if data["order_number"] != "SO-77" || data["customer"] != "Acme" {
		t.Errorf("the record is %v", data)
	}
	if data[stateField] != nil || data[PendingField] != nil {
		t.Error("the approval's own fields went on with the record")
	}
	if got := reportOf(out[0])["status"]; got != statusCompleted {
		t.Errorf("status = %v", got)
	}
}

// Rejecting sends nothing and opens nothing.
func TestARejectedRunTakesTheRejectedOutput(t *testing.T) {
	withSecrets(t, map[string]string{"ERP_PASSWORD": password})
	b := newBench(t, stepsConfig(nil))
	if _, _, err := b.run(t.Context(), record(t, map[string]any{"customer": "Acme"})); err != nil {
		t.Fatal(err)
	}
	out, branch, err := b.decide(t.Context(), "rejected", "wrong customer")
	if err != nil || len(out) != 1 || branch != BranchRejected {
		t.Fatalf("out=%d branch=%q err=%v", len(out), branch, err)
	}
	if len(b.browsers.pages) != 1 {
		t.Errorf("%d browsers were opened, want only the first", len(b.browsers.pages))
	}
	raw, _ := json.Marshal(reportOf(out[0]))
	if !strings.Contains(string(raw), `"status":"rejected"`) || !strings.Contains(string(raw), "wrong customer") {
		t.Errorf("the report is %s", raw)
	}
}

// What was approved is what the settings did at the time.
func TestAnApprovalIsRefusedOnceTheRobotChanged(t *testing.T) {
	withSecrets(t, map[string]string{"ERP_PASSWORD": password})
	b := newBench(t, stepsConfig(nil))
	if _, _, err := b.run(t.Context(), record(t, map[string]any{"customer": "Acme"})); err != nil {
		t.Fatal(err)
	}
	steps := b.config.Config["steps"].([]any)
	steps[3].(map[string]any)["selector"] = "#delete-everything"
	_, _, err := b.decide(t.Context(), "approved", "")
	if err == nil || !strings.Contains(err.Error(), "changed after this approval") || len(b.browsers.pages) != 1 {
		t.Fatalf("err = %v, %d browsers opened", err, len(b.browsers.pages))
	}
}

func TestWithoutApprovalTheRobotSubmitsAtOnce(t *testing.T) {
	withSecrets(t, map[string]string{"ERP_PASSWORD": password})
	b := newBench(t, stepsConfig(map[string]any{"requireApproval": false}))
	out, branch, err := b.run(t.Context(), record(t, map[string]any{"customer": "Acme"}))
	if err != nil || len(out) != 1 || branch != BranchDone || b.browsers.last().sent != 1 || len(b.store.approvals) != 0 {
		t.Fatalf("out=%d branch=%q err=%v sent=%d", len(out), branch, err, b.browsers.last().sent)
	}
}

// A failure after the click that submits may have sent the form, so it must
// not be tried again; one before it may.
func TestAFailureAfterSubmittingIsNotRetried(t *testing.T) {
	withSecrets(t, map[string]string{"ERP_PASSWORD": password})
	for name, tc := range map[string]struct {
		selector string
		unknown  bool
	}{"before": {"#customer", false}, "the click itself": {"#save", true}, "after": {"#number", true}} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, stepsConfig(map[string]any{"requireApproval": false}))
			b.browsers.setup = func(p *fakePage) { p.fails[tc.selector] = errors.New("is not on the page") }
			msg := record(t, map[string]any{"customer": "Acme"})
			out, _, err := b.run(t.Context(), msg)
			if err == nil || errors.Is(err, hermod.ErrOutcomeUnknown) != tc.unknown {
				t.Fatalf("err = %v, want outcome unknown: %v", err, tc.unknown)
			}
			if len(out) != 1 || reportOf(msg)["status"] != statusFailed || !b.browsers.last().closed {
				t.Errorf("out=%d report=%v closed=%v", len(out), reportOf(msg), b.browsers.last().closed)
			}
		})
	}
}

// A preview opens no browser, asks nobody and types no secret.
func TestAPreviewOpensNoBrowser(t *testing.T) {
	b := newBench(t, stepsConfig(map[string]any{"requireApproval": false}))
	msg := record(t, map[string]any{"customer": "Acme"})
	sb := sqlutil.NewSandbox(t.Context())
	defer func() { _ = sb.Rollback() }()
	ctx := sqlutil.WithSandbox(t.Context(), sb)
	out, branch, err := b.run(ctx, msg)
	if err != nil || len(out) != 1 || branch != BranchDone || len(b.browsers.pages) != 0 || len(b.store.approvals) != 0 {
		t.Fatalf("out=%d branch=%q err=%v browsers=%d", len(out), branch, err, len(b.browsers.pages))
	}
	if reportOf(msg)["status"] != statusPreview || msg.Data()["order_number"] == nil {
		t.Errorf("the preview shows %v", msg.Data())
	}

	b.browsers.missing = errors.New("this worker has no browser")
	if _, _, err := b.run(ctx, record(t, nil)); err == nil {
		t.Error("the preview did not say that the robot cannot run here")
	}
}

// A field the record does not have must not turn "the row showing this
// invoice" into "the first row".
func TestAnEmptyTextStopsTheRun(t *testing.T) {
	for name, step := range map[string]map[string]any{
		"text":   {"action": "click", "selector": "tr", "text": "{{.invoice}}"},
		"option": {"action": "select", "selector": "#country", "value": "{{.country}}"},
		"url":    {"action": "goto", "url": "{{.link}}"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, map[string]any{"startUrl": "https://erp.example.com/", "steps": []any{step}})
			_, _, err := b.run(t.Context(), record(t, nil))
			if err == nil || !strings.Contains(err.Error(), "is empty for this record") {
				t.Fatalf("err = %v", err)
			}
			wantLog(t, b.browsers.last(), "goto https://erp.example.com/")
		})
	}
}

func TestASecretWithNoValueStopsTheRun(t *testing.T) {
	withSecrets(t, nil)
	b := newBench(t, stepsConfig(nil))
	_, _, err := b.run(t.Context(), record(t, map[string]any{"customer": "Acme"}))
	if err == nil || !strings.Contains(err.Error(), "secret ERP_PASSWORD has no value") {
		t.Fatalf("err = %v", err)
	}
}

// Pictures go beside the record in the run history, and never into it.
func TestPicturesAreKeptWithTheStep(t *testing.T) {
	withSecrets(t, map[string]string{"ERP_PASSWORD": password})
	for shots, want := range map[string]int{"steps": 6, "last": 1, "none": 0} {
		t.Run(shots, func(t *testing.T) {
			b := newBench(t, stepsConfig(map[string]any{"requireApproval": false, "screenshots": shots}))
			ctx := hermod.WithStepWait(t.Context())
			out, _, err := b.run(ctx, record(t, map[string]any{"customer": "Acme"}))
			if err != nil {
				t.Fatal(err)
			}
			if got := hermod.StepPicturesFrom(ctx); len(got) != want {
				t.Errorf("kept %d pictures, want %d: %v", len(got), want, got)
			}
			if raw, _ := json.Marshal(out[0].Data()); strings.Contains(string(raw), "data:image") {
				t.Error("a picture went on with the record")
			}
		})
	}
}

func TestWaitingForABrowserIsRecordedAsAWait(t *testing.T) {
	b := newBench(t, map[string]any{"startUrl": "https://erp.example.com/", "steps": []any{map[string]any{"action": "screenshot"}}})
	b.browsers.waited = 3 * time.Second
	ctx := hermod.WithStepWait(t.Context())
	if _, _, err := b.run(ctx, record(t, nil)); err != nil {
		t.Fatal(err)
	}
	if w := hermod.StepWaitFrom(ctx); w == nil || w.For != 3*time.Second {
		t.Errorf("wait = %+v", w)
	}
}

func TestATimeLimitIsNamed(t *testing.T) {
	b := newBench(t, map[string]any{"startUrl": "https://erp.example.com/", "timeout": 0.001, "steps": []any{map[string]any{"action": "screenshot"}}})
	b.browsers.setup = func(p *fakePage) {
		time.Sleep(5 * time.Millisecond)
		p.fails["https://erp.example.com/"] = context.DeadlineExceeded
	}
	_, _, err := b.run(t.Context(), record(t, nil))
	if err == nil || !strings.Contains(err.Error(), "longer than its limit of 1ms") {
		t.Fatalf("err = %v", err)
	}
}

// ---------------------------------------------------------------------------
// Abuse
// ---------------------------------------------------------------------------

// The password is typed and nowhere else: not in the record, the report, the
// approval or the error, even when the website shows it back.
func TestASecretLeavesNoTrace(t *testing.T) {
	withSecrets(t, map[string]string{"ERP_PASSWORD": password})
	b := newBench(t, stepsConfig(nil))
	b.browsers.setup = func(p *fakePage) {
		p.reads["#number"] = "logged in with " + password
		p.asked = []string{"use " + password + "?"}
	}
	msg := record(t, map[string]any{"customer": "Acme"})
	if _, _, err := b.run(t.Context(), msg); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.everything(msg, nil), password) {
		t.Error("the held run holds the password")
	}
	out, _, err := b.decide(t.Context(), "approved", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := b.everything(out[0], err); strings.Contains(got, password) || !strings.Contains(got, "logged in with "+mask) {
		t.Errorf("the finished run reads %s", got)
	}

	b.browsers.setup = func(p *fakePage) { p.fails["#customer"] = errors.New("covered by " + password) }
	msg = record(t, map[string]any{"customer": "Acme"})
	if _, _, err := b.run(t.Context(), msg); err == nil || strings.Contains(b.everything(msg, err), password) {
		t.Errorf("the failed run holds the password: %v", err)
	}
}

// A reviewer reads what the page calls its fields, and the selector beside it:
// the page chose the name, the workflow chose the element.
func TestAReviewerReadsThePagesNames(t *testing.T) {
	withSecrets(t, map[string]string{"ERP_PASSWORD": password})
	b := newBench(t, stepsConfig(nil))
	b.browsers.setup = func(p *fakePage) { p.names = map[string]string{"#customer": "Customer", "#save": "Save order"} }
	msg := record(t, map[string]any{"customer": "Acme"})
	if _, _, err := b.run(t.Context(), msg); err != nil {
		t.Fatal(err)
	}
	pending, _ := b.store.approvals[0].Data[PendingField].(map[string]any)
	if pending["action"] != `Click "Save order" (#save)` {
		t.Errorf("action = %v", pending["action"])
	}
	if raw, _ := json.Marshal(pending["filled"]); string(raw) != `[{"field":"#password","value":"••••"},{"field":"Customer","value":"Acme"}]` {
		t.Errorf("filled = %s", raw)
	}
	if raw, _ := json.Marshal(reportOf(msg)); !strings.Contains(string(raw), `Fill in \"Customer\" (#customer)`) {
		t.Errorf("the report reads %s", raw)
	}
}

// One approval covers every step that submits, so the person who gives it is
// told of each.
func TestAReviewerIsToldOfLaterSubmits(t *testing.T) {
	b := newBench(t, stepsConfig(map[string]any{"steps": []any{
		map[string]any{"action": "click", "selector": "#save", "submit": true},
		map[string]any{"action": "click", "selector": "#close"},
		map[string]any{"action": "click", "selector": ".row", "text": "{{.customer}}", "submit": true},
	}}))
	if _, _, err := b.run(t.Context(), record(t, map[string]any{"customer": "Acme"})); err != nil {
		t.Fatal(err)
	}
	pending, _ := b.store.approvals[0].Data[PendingField].(map[string]any)
	if raw, _ := json.Marshal(pending["then"]); string(raw) != `["Click .row showing \"Acme\""]` {
		t.Errorf("then = %s", raw)
	}
}

// A source cannot send a record that carries an approval's state, and a
// record's value that looks like a template is only text.
func TestARecordCannotSteerTheRobot(t *testing.T) {
	withSecrets(t, map[string]string{"ERP_PASSWORD": password})
	b := newBench(t, stepsConfig(map[string]any{"requireApproval": false}))
	msg := record(t, map[string]any{
		"customer": `{{secret("ERP_PASSWORD")}}`,
		stateField: `{"print":"x"}`, PendingField: map[string]any{"action": "Click nothing"},
	})
	out, _, err := b.run(t.Context(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if d := out[0].Data(); d[stateField] != nil || d[PendingField] != nil {
		t.Errorf("planted fields went on: %v", d)
	}
	if got := strings.Join(b.browsers.last().log, "\n"); !strings.Contains(got, `fill #customer={{secret("ERP_PASSWORD")}} conceal=false`) {
		t.Errorf("the record's text was read as a template:\n%s", got)
	}
}
