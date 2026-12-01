// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package advanced

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/infra/dbactivity"
)

type stubPlanner struct{ seen []string }

func (p *stubPlanner) PlanHeld(_ context.Context, _ *sql.DB, statement string) (dbactivity.Plan, error) {
	p.seen = append(p.seen, statement)
	return dbactivity.Plan{Verdict: "reads every row of public.audit"}, nil
}

// A step that waited behind long SQL steps was told only which steps they
// were, not why they were slow: Hermod never kept their statements, so it
// could not read their plans. An Execute SQL step now records its statement,
// with the values left as parameters, while it holds its slot, and a step
// refused a slot carries a way to read the holders' plans.
func TestExecuteSQLBusyAnswerCanExplainTheSlotHolders(t *testing.T) {
	tr, reg := newExecSQLFixture(t)
	d := dbactivity.For("test|" + t.Name())
	d.SetLimit(1)
	dbactivity.Bind(reg.db, d)
	t.Cleanup(func() { dbactivity.Unbind(reg.db) })

	held, err := beginStatement(t.Context(), reg.db, "UPDATE audit SET note = $1 WHERE id = $2")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(held)
	if qs := d.Longest(1, 0); len(qs) != 1 || qs[0].Statement != "UPDATE audit SET note = $1 WHERE id = $2" || qs[0].Pool != reg.db {
		t.Fatalf("the running step was tracked as %+v, want its statement and pool", qs)
	}

	_, err = runExecSQL(t, tr, reg, map[string]any{
		"sourceId": "src1", "queryTemplate": "INSERT INTO audit (id, note) VALUES ('1', 'x')", "timeout": "50ms",
	}, nil)
	var busy *hermod.Busy
	if !errors.As(err, &busy) {
		t.Fatalf("err = %v, want a *hermod.Busy", err)
	}
	if busy.Explain == nil {
		t.Fatal("the busy answer cannot explain its holders")
	}
	p := &stubPlanner{}
	got := busy.Explain(context.WithValue(t.Context(), hermod.RegistryKey, p))
	if len(got) != 1 || got[0].Verdict != "reads every row of public.audit" {
		t.Errorf("Explain() = %+v, want the holder with its plan's verdict", got)
	}
	if len(p.seen) != 1 || p.seen[0] != "UPDATE audit SET note = $1 WHERE id = $2" {
		t.Errorf("planned %q, want the holder's statement", p.seen)
	}
}
