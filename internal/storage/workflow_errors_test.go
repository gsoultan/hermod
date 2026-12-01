// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package storage

import (
	"testing"
	"time"
)

// Five hundred failed messages used to be five hundred log lines. One cause at
// one step is one problem, so the varying parts of an error (ids, values,
// durations) must not split it into many.
func TestErrorCauseKeyIgnoresWhatVariesBetweenMessages(t *testing.T) {
	a := ErrorCauseKey("", `lookup "cust-1042" timed out after 30012ms on row 7`)
	b := ErrorCauseKey("", `lookup "cust-77" timed out after 30001ms on row 912`)
	if a != b {
		t.Fatalf("one cause split in two:\n%s\n%s", a, b)
	}
	if c := ErrorCauseKey("", "connection refused"); c == a {
		t.Fatal("two causes folded into one")
	}
	// A diagnosis names its cause by kind, whatever the text says.
	if ErrorCauseKey("slow_query", "x") != ErrorCauseKey("slow_query", "y") {
		t.Fatal("a diagnosed cause must group by its kind")
	}
}

func TestWorkflowErrorIDIsStablePerFlowStepAndCause(t *testing.T) {
	k := ErrorCauseKey("", "connection refused")
	// Built from fresh inputs each time, as a restart would.
	if WorkflowErrorID("wf", "n1", "", k) != WorkflowErrorID("wf", "n1", "", ErrorCauseKey("", "connection refused")) {
		t.Fatal("same problem, two ids")
	}
	if WorkflowErrorID("wf", "n1", "", k) == WorkflowErrorID("wf", "n2", "", k) {
		t.Fatal("two steps, one id")
	}
	if WorkflowErrorID("wf", "", "s1", k) == WorkflowErrorID("wf", "s1", "", k) {
		t.Fatal("a node and a sink with the same id must not share a problem")
	}
}

func TestMergeWorkflowErrorCountsAndKeepsTheLatest(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 9, 41, 0, 0, time.UTC)
	cur := WorkflowError{ID: "e", Count: 10, FirstFailedAt: t0, LastFailedAt: t0.Add(time.Minute), Error: "old", LastMessageID: "m1"}
	got := MergeWorkflowError(cur, WorkflowError{ID: "e", Count: 3, FirstFailedAt: t0.Add(2 * time.Minute), LastFailedAt: t0.Add(3 * time.Minute), Error: "new", LastMessageID: "m9"})
	if got.Count != 13 || !got.FirstFailedAt.Equal(t0) || !got.LastFailedAt.Equal(t0.Add(3*time.Minute)) || got.Error != "new" || got.LastMessageID != "m9" {
		t.Fatalf("merged %+v", got)
	}
}

// "Mark as fixed" closes the problem. A failure after it is a new incident:
// counting it onto the old total would say the fix did nothing.
func TestMergeWorkflowErrorReopensAFixedProblemAsANewIncident(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	cur := WorkflowError{ID: "e", Count: 212, FirstFailedAt: t0, LastFailedAt: t0.Add(time.Hour), FixedAt: t0.Add(2 * time.Hour), FixedBy: "gembit"}
	got := MergeWorkflowError(cur, WorkflowError{ID: "e", Count: 1, FirstFailedAt: t0.Add(3 * time.Hour), LastFailedAt: t0.Add(3 * time.Hour)})
	if got.Count != 1 || !got.FirstFailedAt.Equal(t0.Add(3*time.Hour)) || !got.FixedAt.IsZero() || got.FixedBy != "" {
		t.Fatalf("a failure after the fix must start over, got %+v", got)
	}
}

func TestMergeWorkflowErrorKeepsAFixThatCameAfterTheFailures(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	cur := WorkflowError{ID: "e", Count: 5, FirstFailedAt: t0, LastFailedAt: t0, FixedAt: t0.Add(time.Hour)}
	// A flush that was in flight when the fix was made carries failures from
	// before it: they belong to the fixed incident.
	got := MergeWorkflowError(cur, WorkflowError{ID: "e", Count: 2, FirstFailedAt: t0.Add(time.Minute), LastFailedAt: t0.Add(2 * time.Minute)})
	if got.FixedAt.IsZero() || got.Count != 7 {
		t.Fatalf("got %+v", got)
	}
}

func TestErrorHeadlineIsShortAndReadable(t *testing.T) {
	long := "db_lookup: failed to execute lookup query: pq: canceling statement due to statement timeout; and then a very long tail " + string(make([]byte, 400))
	h := ErrorHeadline("", long)
	if len([]rune(h)) > maxErrorHeadline+1 {
		t.Fatalf("headline is %d runes long", len([]rune(h)))
	}
	if got := ErrorHeadline("The lookup's own query was too slow", long); got != "The lookup's own query was too slow" {
		t.Fatalf("a diagnosis headline must win, got %q", got)
	}
}
