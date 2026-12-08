// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package vhostmove

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
)

// A move used to be refused whenever the new vhost lacked a secret the flow
// read, with one long error naming every unresolved reference. The person then
// had to copy each secret by hand and, afterwards, find and delete the ones the
// old vhost no longer needed. These tests pin down the rules that replace that:
// a secret the new vhost lacks is copied, one it has is left alone, and the old
// vhost's copy is removed only when nothing left there reads it.

// secretFixture is "Training analysis" leaving academic for osiris.
func secretFixture() (*modelStore, *fakeVault, fakeSecrets, storage.Workflow) {
	st := &modelStore{fakeStore: newFakeStore(), models: map[string][]storage.MLModel{
		"academic": {{VHost: "academic", Name: "scorer", TokenSecret: "MODEL_TOKEN"}},
	}}
	st.addSource(storage.Source{ID: "pg", Name: "Training records", Type: "mysql", VHost: "academic", Config: map[string]string{
		"host": "{{secret.POSTGRE_HOST}}", "password": "{{secret.POSTGRE_PASSWORD}}",
		"user": "{{secret.POSTGRE_USER}}", "port": "{{secret.POSTGRE_PORT}}", "use_cdc": "false",
	}})
	st.addSource(storage.Source{ID: "cdc", Name: "Academic Postgres", Type: "postgres", VHost: "academic", Config: map[string]string{
		"password": "{{secret.CDC_PASSWORD}}", "use_cdc": "true",
	}})
	st.addSink(storage.Sink{ID: "mail", Name: "Waiting approval mail", Type: "http", VHost: "academic", Config: map[string]string{
		"base_url": "{{secret.PANMAIL_GATEWAYURL}}", "from": "{{secret.SMTP_FROM}}",
	}})
	mask := storage.WorkflowNode{ID: "mask", Type: "transformation", Config: map[string]any{
		"label":      "Mask email",
		"expression": `hash(email, secret("EMAIL_SALT"))`,
		"headers":    []any{map[string]any{"key": "X-Key", "value": "{{secret.GLOBAL_KEY}}"}},
		"optional":   `{{secret("OPTIONAL", "none")}}`,
		"token":      "{{secret.MODEL_TOKEN}}",
		"callback":   "{{secret.ML_CALLBACK_SECRET}}",
		"_cache":     "{{secret.ENGINE_ONLY}}",
	}}
	wf := flow("training", "osiris", srcNode("n1", "pg"), srcNode("n2", "cdc"), mask, sinkNode("n4", "mail"))
	st.addWorkflow(flow("training", "academic", wf.Nodes...))
	st.addWorkflow(storage.Workflow{ID: "grades", Name: "Grades export", VHost: "academic", Nodes: []storage.WorkflowNode{
		srcNode("g1", "cdc"),
		{ID: "g2", Type: "transformation", Config: map[string]any{"user": "{{secret.POSTGRE_USER}}"}},
	}})
	st.addWorkflow(storage.Workflow{ID: "catalog", Name: "Course catalog", VHost: "academic", Nodes: []storage.WorkflowNode{sinkNode("c1", "mail")}})

	vault := newFakeVault(map[string]map[string]string{
		"academic": {
			"POSTGRE_HOST": "pg.academic", "POSTGRE_PASSWORD": "pw", "POSTGRE_USER": "trainer", "POSTGRE_PORT": "5432",
			"PANMAIL_GATEWAYURL": "https://mail", "SMTP_FROM": "noreply@x", "MODEL_TOKEN": "tok",
			"ML_CALLBACK_SECRET": "cb", "CDC_PASSWORD": "cdc", "ENGINE_ONLY": "e",
		},
		"osiris": {"POSTGRE_PORT": "6543", "SMTP_FROM": "noreply@x"},
	})
	// The global manager, which every vhost falls back to.
	global := fakeSecrets{values: map[string]map[string]string{"": {"GLOBAL_KEY": "g"}}}
	return st, vault, global, wf
}

func secretFor(t *testing.T, p Plan, name string) Secret {
	t.Helper()
	for _, s := range p.Secrets {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("plan has no secret %s: %+v", name, p.Secrets)
	return Secret{}
}

func TestPlanDecidesEachSecret(t *testing.T) {
	st, vault, global, wf := secretFixture()
	p, err := Planner{Store: st, Secrets: global, Vault: vault}.Plan(t.Context(), wf, "academic")
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name      string
		action    SecretAction
		removeOld bool
		usedBy    []string
	}{
		// Osiris lacks it and nothing left in academic reads it: it moves.
		{"POSTGRE_HOST", SecretCopy, true, nil},
		{"POSTGRE_PASSWORD", SecretCopy, true, nil},
		// Grades export still reads it in academic: copied, academic keeps it.
		{"POSTGRE_USER", SecretCopy, false, []string{"Grades export"}},
		// The sink is copied, so its original stays in academic and still reads these.
		{"PANMAIL_GATEWAYURL", SecretCopy, false, []string{"Waiting approval mail"}},
		{"SMTP_FROM", SecretExists, false, []string{"Waiting approval mail"}},
		// Osiris has its own port: left alone, and the flow now reads Osiris's.
		{"POSTGRE_PORT", SecretDiffers, true, nil},
		// An ML model in academic sends it as its token.
		{"MODEL_TOKEN", SecretCopy, false, []string{"ML model scorer"}},
		// Hermod itself signs ML job callbacks with it: never removed.
		{"ML_CALLBACK_SECRET", SecretCopy, false, []string{"ML job callbacks"}},
		{"GLOBAL_KEY", SecretGlobal, false, nil},
		{"EMAIL_SALT", SecretMissing, false, nil},
	}
	for _, c := range cases {
		got := secretFor(t, p, c.name)
		if got.Action != c.action || got.RemoveOld != c.removeOld || !slices.Equal(got.UsedBy, c.usedBy) {
			t.Errorf("%s: action %s remove_old %v used_by %v; want %s %v %v", c.name, got.Action, got.RemoveOld, got.UsedBy, c.action, c.removeOld, c.usedBy)
		}
	}
	if got := secretFor(t, p, "POSTGRE_HOST").ReadBy; !slices.Equal(got, []string{"Training records"}) {
		t.Errorf("POSTGRE_HOST read by %v", got)
	}
	if got := secretFor(t, p, "EMAIL_SALT").ReadBy; !slices.Equal(got, []string{"Mask email"}) {
		t.Errorf("EMAIL_SALT read by %v", got)
	}
	// A reference with a fallback works without the secret; a connection that
	// stays shared keeps reading its own vhost's; an engine cache is no setting.
	for _, absent := range []string{"OPTIONAL", "CDC_PASSWORD", "ENGINE_ONLY"} {
		if slices.ContainsFunc(p.Secrets, func(s Secret) bool { return s.Name == absent }) {
			t.Errorf("%s is listed, but nothing that moves needs it", absent)
		}
	}
	// The one thing that stops the save is the secret nobody has, named once.
	if len(p.Problems) != 1 || p.Problems[0].Kind != ProblemMissingSecret || p.Problems[0].Subject != "EMAIL_SALT" {
		t.Errorf("problems = %+v, want only EMAIL_SALT missing", p.Problems)
	}
	// Problems first, then what the person should look at, so the panel can
	// show them in order.
	if p.Secrets[0].Name != "EMAIL_SALT" || p.Secrets[1].Name != "POSTGRE_PORT" {
		t.Errorf("order = %v", secretNames(p.Secrets))
	}
}

func secretNames(list []Secret) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		out = append(out, s.Name)
	}
	return out
}

// moveSecrets plans the fixture once EMAIL_SALT has a value in osiris, and
// carries it out up to the save.
func moveSecrets(t *testing.T, st *modelStore, vault *fakeVault, global fakeSecrets, wf storage.Workflow, keep ...string) (Mover, *Done) {
	t.Helper()
	vault.values["osiris"]["EMAIL_SALT"] = "salt"
	p, err := Planner{Store: st, Secrets: global, Vault: vault}.Plan(t.Context(), wf, "academic")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Problems) > 0 {
		t.Fatalf("problems: %+v", p.Problems)
	}
	p.KeepOld(keep)
	m := Mover{Store: st, Updater: st, Vault: vault, NewID: ids(), Actor: "gembit"}
	_, done, err := m.Apply(t.Context(), p, wf)
	if err != nil {
		t.Fatal(err)
	}
	return m, done
}

func TestApplyCopiesTheSecretsAndFinishRemovesTheUnused(t *testing.T) {
	st, vault, global, wf := secretFixture()
	var forgot []string
	m, done := moveSecrets(t, st, vault, global, wf, "POSTGRE_PASSWORD")
	m.ForgetSecret = func(vhost, name string) { forgot = append(forgot, vhost+"/"+name) }

	want := []string{"EMAIL_SALT", "ML_CALLBACK_SECRET", "MODEL_TOKEN", "PANMAIL_GATEWAYURL", "POSTGRE_HOST", "POSTGRE_PASSWORD", "POSTGRE_PORT", "POSTGRE_USER", "SMTP_FROM"}
	if got := vault.names("osiris"); !slices.Equal(got, want) {
		t.Errorf("osiris after Apply = %v, want %v", got, want)
	}
	if vault.values["osiris"]["POSTGRE_PORT"] != "6543" {
		t.Error("Osiris's own POSTGRE_PORT was overwritten")
	}
	if vault.values["osiris"]["POSTGRE_HOST"] != "pg.academic" {
		t.Error("the copy does not hold academic's value")
	}
	for _, put := range vault.puts {
		if put.UpdatedBy != "gembit" || put.VHost != "osiris" {
			t.Errorf("copy written as %+v", put)
		}
	}
	// Nothing is removed before the workflow is saved.
	if !vault.inAcademic("POSTGRE_HOST") {
		t.Fatal("Apply removed a secret before the save")
	}

	report := m.Finish(t.Context(), done, "training")
	if vault.inAcademic("POSTGRE_HOST") || vault.inAcademic("POSTGRE_PORT") {
		t.Errorf("academic still holds what nothing there reads: %v", vault.names("academic"))
	}
	for _, kept := range []string{"POSTGRE_PASSWORD", "POSTGRE_USER", "PANMAIL_GATEWAYURL", "SMTP_FROM", "MODEL_TOKEN", "ML_CALLBACK_SECRET", "CDC_PASSWORD"} {
		if !vault.inAcademic(kept) {
			t.Errorf("academic lost %s", kept)
		}
	}
	if s := secretFor(t, report, "POSTGRE_HOST"); !s.Copied || !s.Removed {
		t.Errorf("report for POSTGRE_HOST: %+v", s)
	}
	if s := secretFor(t, report, "POSTGRE_PASSWORD"); !s.Kept || s.Removed {
		t.Errorf("POSTGRE_PASSWORD was to be kept: %+v", s)
	}
	if !slices.Contains(forgot, "academic/POSTGRE_HOST") {
		t.Errorf("the cached value of a removed secret was not dropped: %v", forgot)
	}
}

func TestFinishKeepsASecretSomethingStartedReading(t *testing.T) {
	st, vault, global, wf := secretFixture()
	m, done := moveSecrets(t, st, vault, global, wf)
	// Between the plan and the save, someone points another flow at it.
	st.addWorkflow(storage.Workflow{ID: "late", Name: "Late flow", VHost: "academic", Nodes: []storage.WorkflowNode{
		{ID: "l1", Type: "transformation", Config: map[string]any{"host": "{{secret.POSTGRE_HOST}}"}},
	}})
	report := m.Finish(t.Context(), done, "training")
	if !vault.inAcademic("POSTGRE_HOST") {
		t.Fatal("removed a secret a flow in academic now reads")
	}
	if s := secretFor(t, report, "POSTGRE_HOST"); s.Removed || s.Note == "" {
		t.Errorf("the report does not say why it was kept: %+v", s)
	}
}

func TestFinishKeepsEverythingWhenItCannotCheck(t *testing.T) {
	st, vault, global, wf := secretFixture()
	m, done := moveSecrets(t, st, vault, global, wf)
	st.err = errors.New("models table locked")
	report := m.Finish(t.Context(), done, "training")
	if !vault.inAcademic("POSTGRE_HOST") {
		t.Fatal("removed a secret without knowing whether an ML model reads it")
	}
	if s := secretFor(t, report, "POSTGRE_HOST"); s.Removed || s.Note == "" {
		t.Errorf("report: %+v", s)
	}
}

func TestApplyLeavesASecretTheNewVHostGotMeanwhile(t *testing.T) {
	st, vault, global, wf := secretFixture()
	vault.values["osiris"]["EMAIL_SALT"] = "salt"
	p, err := Planner{Store: st, Secrets: global, Vault: vault}.Plan(t.Context(), wf, "academic")
	if err != nil {
		t.Fatal(err)
	}
	vault.values["osiris"]["POSTGRE_HOST"] = "pg.osiris"
	m := Mover{Store: st, Updater: st, Vault: vault, NewID: ids()}
	_, done, err := m.Apply(t.Context(), p, wf)
	if err != nil {
		t.Fatal(err)
	}
	if vault.values["osiris"]["POSTGRE_HOST"] != "pg.osiris" {
		t.Error("overwrote a secret osiris saved after the plan")
	}
	if s := secretFor(t, done.Plan(), "POSTGRE_HOST"); s.Copied || s.Action != SecretDiffers {
		t.Errorf("report: %+v", s)
	}
}

func TestUndoRemovesTheCopiedSecrets(t *testing.T) {
	st, vault, global, wf := secretFixture()
	m, done := moveSecrets(t, st, vault, global, wf)
	if err := m.Undo(t.Context(), done); err != nil {
		t.Fatal(err)
	}
	if got := vault.names("osiris"); !slices.Equal(got, []string{"EMAIL_SALT", "POSTGRE_PORT", "SMTP_FROM"}) {
		t.Errorf("osiris after Undo = %v", got)
	}
	if st.sources["pg"].VHost != "academic" {
		t.Error("the moved source was not moved back")
	}
}

func TestAFailedCopyUndoesTheWholeMove(t *testing.T) {
	st, vault, global, wf := secretFixture()
	vault.values["osiris"]["EMAIL_SALT"] = "salt"
	p, err := Planner{Store: st, Secrets: global, Vault: vault}.Plan(t.Context(), wf, "academic")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	// Fail the third copy.
	m := Mover{Store: st, Updater: st, Vault: &failingAfter{fakeVault: vault, n: 2, calls: &calls}, NewID: ids()}
	if _, _, err := m.Apply(t.Context(), p, wf); err == nil {
		t.Fatal("Apply succeeded with a failing secret store")
	}
	if got := vault.names("osiris"); !slices.Equal(got, []string{"EMAIL_SALT", "POSTGRE_PORT", "SMTP_FROM"}) {
		t.Errorf("osiris after a failed Apply = %v", got)
	}
	if st.sources["pg"].VHost != "academic" {
		t.Error("the moved source was not moved back")
	}
}

// failingAfter lets n puts through and fails the next.
type failingAfter struct {
	*fakeVault
	n     int
	calls *int
}

func (f *failingAfter) PutVHostSecret(ctx context.Context, s storage.VHostSecret) error {
	*f.calls++
	if *f.calls > f.n {
		return errors.New("secret store unavailable")
	}
	return f.fakeVault.PutVHostSecret(ctx, s)
}

func TestApplyRefusesAMissingSecret(t *testing.T) {
	st, vault, global, wf := secretFixture()
	p, err := Planner{Store: st, Secrets: global, Vault: vault}.Plan(t.Context(), wf, "academic")
	if err != nil {
		t.Fatal(err)
	}
	m := Mover{Store: st, Updater: st, Vault: vault, NewID: ids()}
	if _, _, err := m.Apply(t.Context(), p, wf); !errors.Is(err, ErrProblems) {
		t.Fatalf("Apply = %v, want ErrProblems", err)
	}
	if got := vault.names("osiris"); len(got) != 2 {
		t.Errorf("a refused move wrote secrets: %v", got)
	}
}
