// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package registry

import (
	"database/sql"
	"errors"
	"reflect"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/advisor/queryplan"
	"github.com/gsoultan/hermod/pkg/comm/transformer/lookup"
)

// A lookup that ran out of time on a database that was answering reads its
// query's plan through the registry, so the error says why the query is slow.
var _ lookup.SlowLookupPlanner = (*Registry)(nil)

// A database the plan reader does not handle is not a failure to report: the
// lookup's error then says only what the ping found.
func TestPlanSlowLookupSaysWhenTheDatabaseCannotBePlanned(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	_, err = (&Registry{}).PlanSlowLookup(t.Context(), db, "SELECT 1")
	if !errors.Is(err, lookup.ErrUnplannable) {
		t.Errorf("err = %v, want lookup.ErrUnplannable", err)
	}
}

// The plan's findings reach the lookup's diagnosis field by field, so the Runs
// tab can show each proposed index with its own SQL to copy. What the plan
// already does well is left out: a failed lookup's diagnosis lists what to
// change.
func TestSlowLookupFindingsKeepEachFixAndDropWhatIsFine(t *testing.T) {
	got := planFindings([]queryplan.Finding{
		{Rule: queryplan.RuleIndexUsed, Severity: queryplan.SeverityOK, Title: "Uses index a"},
		{Rule: queryplan.RuleWrappedColumn, Severity: queryplan.SeverityWarn, Table: "etl.IV", Title: "t", Detail: "d",
			Expr: `lower("DocNo")`, Defeats: []string{`idx on "DocNo"`}, Proposal: "CREATE INDEX x"},
	})
	if len(got) != 1 {
		t.Fatalf("got %d findings, want only the one to act on: %+v", len(got), got)
	}
	want := hermod.PlanFinding{Rule: queryplan.RuleWrappedColumn, Severity: queryplan.SeverityWarn, Table: "etl.IV", Title: "t",
		Detail: "d", Expr: `lower("DocNo")`, Defeats: []string{`idx on "DocNo"`}, Proposal: "CREATE INDEX x"}
	if !reflect.DeepEqual(got[0], want) {
		t.Errorf("finding = %+v, want %+v", got[0], want)
	}
}
