// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package lookup

import (
	"context"
	"strings"
	"testing"

	"github.com/gsoultan/hermod"
)

// --- a diagnosed lookup timeout was one unreadable sentence ---
//
// Reported Nov 2026: a DB Lookup that timed out on a query comparing
// TRIM(lower(col)) on five columns showed, on the Runs tab, one
// 2,600-character string: the verdict, the ping, the pool, five findings each
// with its CREATE INDEX, and "timeout: context deadline exceeded", joined by
// colons. The error now carries a hermod.Diagnosis -- what happened, the
// evidence, and what to do as separate steps with each index on its own -- so
// the UI can lay it out. The error's text is unchanged, for logs.

func wrappedFinding(table, expr, sqlText string, defeats ...string) hermod.PlanFinding {
	return hermod.PlanFinding{Rule: "wrapped_column", Severity: "warn", Table: table, Expr: expr,
		Title: "A function on the column stops index use on " + table, Defeats: defeats, Proposal: sqlText}
}

func TestSlowLookupTimeoutCarriesAReadableDiagnosis(t *testing.T) {
	reg, _ := slowQueryRegistry(t)
	pr := &planningRegistry{fullFakeRegistry: reg, verdict: "the plan verdict", findings: []hermod.PlanFinding{
		wrappedFinding("etl.IV", `TRIM(BOTH FROM lower(("DocNo")::text))`, "CREATE INDEX a", "idx_etl_iv_doc_no on \"DocNo\""),
		wrappedFinding("etl.IV", `TRIM(BOTH FROM lower("Branch"))`, "CREATE INDEX b"),
		wrappedFinding("public.sales_orders", `TRIM(BOTH FROM lower((doc_no)::text))`, "CREATE INDEX c"),
	}}

	err := runHungLookup(context.WithValue(t.Context(), hermod.RegistryKey, pr), t, tableLookupConfig(map[string]any{"timeout": "100ms"}))
	d := hermod.DiagnosisOf(err)
	if d == nil {
		t.Fatalf("a diagnosed timeout carried no diagnosis: %v", err)
	}
	if d.Kind != hermod.DiagnosisSlowQuery || d.Headline != "The lookup's own query was too slow" {
		t.Errorf("Kind, Headline = %q, %q", d.Kind, d.Headline)
	}
	if !strings.Contains(d.Summary, "100ms") {
		t.Errorf("the summary does not name the time limit: %q", d.Summary)
	}
	wantFact(t, d.Facts, "Database answered in", hermod.FactOK)
	wantFact(t, d.Facts, "of 5 connections busy", hermod.FactOK)
	wantFact(t, d.Facts, "3 full table scans", hermod.FactWarn)

	if len(d.Steps) != 3 {
		t.Fatalf("got %d steps, want compare-plain-columns, or-add-indexes, time limit: %+v", len(d.Steps), d.Steps)
	}
	fix, idx, limit := d.Steps[0], d.Steps[1], d.Steps[2]
	if fix.Kind != hermod.StepEditQuery || !fix.Best || !strings.Contains(fix.Detail, "etl.IV and public.sales_orders") {
		t.Errorf("first step = %+v, want the best fix: compare the plain columns, naming both tables", fix)
	}
	if idx.Kind != hermod.StepCreateIndex || !idx.Alternative || len(idx.Findings) != 3 || idx.Title != "Add 3 indexes that match the query" {
		t.Errorf("second step = %+v, want the 3 indexes as an alternative", idx)
	}
	if idx.Findings[0].Proposal != "CREATE INDEX a" {
		t.Errorf("an index lost its SQL: %+v", idx.Findings[0])
	}
	if limit.Kind != hermod.StepRaiseTimeLimit {
		t.Errorf("last step = %+v, want raising the time limit, last", limit)
	}
	if !strings.Contains(err.Error(), "the time went on the lookup's own query") {
		t.Errorf("the error's text changed: %v", err)
	}
}

// A plan with nothing to change says so, and points at the database instead of
// suggesting an index.
func TestSlowLookupWithAGoodPlanPointsAtTheDatabase(t *testing.T) {
	reg, _ := slowQueryRegistry(t)
	pr := &planningRegistry{fullFakeRegistry: reg, verdict: "every table it reads is reached through an index"}
	err := runHungLookup(context.WithValue(t.Context(), hermod.RegistryKey, pr), t, tableLookupConfig(map[string]any{"timeout": "100ms"}))
	d := hermod.DiagnosisOf(err)
	if d == nil {
		t.Fatalf("no diagnosis: %v", err)
	}
	wantFact(t, d.Facts, "Query plan uses indexes", hermod.FactOK)
	if len(d.Steps) == 0 || d.Steps[0].Kind != hermod.StepCheckDatabase || !strings.Contains(d.Steps[0].Detail, "every table it reads") {
		t.Errorf("steps = %+v, want a look at the database first, with the plan's verdict", d.Steps)
	}
}

func TestLockedLookupSaysWhoHoldsTheLock(t *testing.T) {
	reg, _ := slowQueryRegistry(t)
	pr := &planningRegistry{fullFakeRegistry: reg, locked: true,
		verdict: "even planning it had to wait for a lock: public.orders is locked ACCESS EXCLUSIVE by session 42"}
	err := runHungLookup(context.WithValue(t.Context(), hermod.RegistryKey, pr), t, tableLookupConfig(map[string]any{"timeout": "100ms"}))
	d := hermod.DiagnosisOf(err)
	if d == nil || d.Kind != hermod.DiagnosisLockWait {
		t.Fatalf("diagnosis = %+v, want a lock wait", d)
	}
	if len(d.Steps) == 0 || d.Steps[0].Kind != hermod.StepEndLock || !strings.Contains(d.Steps[0].Detail, "session 42") {
		t.Errorf("steps = %+v, want ending the lock, naming the session", d.Steps)
	}
}

func TestUnansweredLookupSaysTheDatabaseDidNotAnswer(t *testing.T) {
	reg, _ := hangingLookupRegistry(t)
	reg.db.SetMaxOpenConns(5)
	pr := &planningRegistry{fullFakeRegistry: reg}
	err := runHungLookup(context.WithValue(t.Context(), hermod.RegistryKey, pr), t, tableLookupConfig(map[string]any{"timeout": "100ms"}))
	d := hermod.DiagnosisOf(err)
	if d == nil || d.Kind != hermod.DiagnosisNoAnswer || d.Headline != "The database did not answer" {
		t.Fatalf("diagnosis = %+v, want the database not answering", d)
	}
	wantFact(t, d.Facts, "did not answer a ping", hermod.FactErr)
	if len(d.Steps) == 0 || d.Steps[0].Kind != hermod.StepCheckDatabase {
		t.Errorf("steps = %+v, want checking the database", d.Steps)
	}
}

func wantFact(t *testing.T, facts []hermod.DiagnosisFact, value, state string) {
	t.Helper()
	for _, f := range facts {
		if strings.Contains(f.Value, value) {
			if f.State != state {
				t.Errorf("fact %q is %q, want %q", f.Value, f.State, state)
			}
			return
		}
	}
	t.Errorf("no fact says %q: %+v", value, facts)
}
