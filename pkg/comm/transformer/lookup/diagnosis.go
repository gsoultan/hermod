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
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gsoultan/hermod"
)

// ruleWrappedColumn is the query-plan rule for a column compared through a
// function, such as TRIM(lower(col)), which no plain index on it serves.
const ruleWrappedColumn = "wrapped_column"

// diagnosis lays out what Hermod found about a lookup that ran out of time:
// what happened, the evidence, and what to do, in the order worth trying.
// The error's text says the same in one sentence, for logs; this is what the
// Runs tab and the dead letters page show.
func (s *slowLookup) diagnosis(timeout time.Duration) *hermod.Diagnosis {
	switch {
	case !s.answered:
		return s.noAnswer(timeout)
	case s.read.Locked:
		return s.lockWait(timeout)
	default:
		return s.slowQuery(timeout)
	}
}

func (s *slowLookup) noAnswer(timeout time.Duration) *hermod.Diagnosis {
	return &hermod.Diagnosis{
		Kind:     hermod.DiagnosisNoAnswer,
		Headline: "The database did not answer",
		Summary: fmt.Sprintf("The lookup had no answer within its %s time limit, and the database did not answer a ping "+
			"within %s either. It is down, overloaded, or PgBouncer has no server connection to give. "+
			"The step failed this message rather than hang.", timeout, pingTimeout),
		Facts: append([]hermod.DiagnosisFact{
			{Label: "Database", Value: fmt.Sprintf("Database did not answer a ping within %s", pingTimeout), State: hermod.FactErr},
		}, s.poolFact()...),
		Steps: []hermod.DiagnosisStep{{Kind: hermod.StepCheckDatabase, Title: "Check that the database and PgBouncer are up",
			Detail: "The source's Diagnosis tab shows what is running on it and what it is waiting on. " +
				"Replay the dead letters once the database answers again."}},
		Details: s.details(timeout, "No answer"),
	}
}

func (s *slowLookup) lockWait(timeout time.Duration) *hermod.Diagnosis {
	return &hermod.Diagnosis{
		Kind:     hermod.DiagnosisLockWait,
		Headline: "The lookup was waiting on a lock",
		Summary: fmt.Sprintf("It ran past its %s time limit while another session held a lock on one of its tables. "+
			"The database was answering, so the step failed this message instead of waiting longer.", timeout),
		Facts: append(s.answeredFacts(), hermod.DiagnosisFact{Label: "Lock", Value: "A table it reads is locked", State: hermod.FactErr}),
		Steps: []hermod.DiagnosisStep{
			{Kind: hermod.StepEndLock, Title: "End the transaction holding the lock", Detail: sentence(s.read.Verdict)},
			{Kind: hermod.StepCheckDatabase, Title: "See everything waiting on it",
				Detail: "The source's Diagnosis tab shows the sessions holding and waiting on locks right now."},
		},
		Details: s.details(timeout, "On a lock"),
	}
}

func (s *slowLookup) slowQuery(timeout time.Duration) *hermod.Diagnosis {
	scans := s.scans()
	facts := s.answeredFacts()
	switch {
	case s.planErr != "":
		facts = append(facts, hermod.DiagnosisFact{Label: "Query plan", Value: "Query plan could not be read"})
	case scans > 0:
		facts = append(facts, hermod.DiagnosisFact{Label: "Query plan", Value: count(scans, "full table scan", "full table scans"), State: hermod.FactWarn})
	case s.read.Verdict != "":
		facts = append(facts, hermod.DiagnosisFact{Label: "Query plan", Value: "Query plan uses indexes", State: hermod.FactOK})
	}
	return &hermod.Diagnosis{
		Kind:     hermod.DiagnosisSlowQuery,
		Headline: "The lookup's own query was too slow",
		Summary: fmt.Sprintf("It ran past this step's %s time limit while the database was answering normally, "+
			"so the step failed this message instead of waiting longer.", timeout),
		Facts:   facts,
		Steps:   append(s.planSteps(), timeLimitStep()),
		Details: s.details(timeout, "In the query"),
	}
}

// planSteps are what the plan says to change, best first.
func (s *slowLookup) planSteps() []hermod.DiagnosisStep {
	if s.planErr != "" {
		return []hermod.DiagnosisStep{{Kind: hermod.StepNote, Title: "Hermod could not read the query's plan",
			Detail: "Reading it failed: " + s.planErr + ". The Tuning tab's lookup check reads it again on demand."}}
	}
	var wrapped, rewrites, indexes, notes []hermod.PlanFinding
	for _, f := range s.read.Findings {
		switch {
		case f.Severity == "ok":
		case f.Rule == ruleWrappedColumn && f.Proposal != "":
			wrapped = append(wrapped, f)
		case f.Rewrite != "":
			rewrites = append(rewrites, f)
		case f.Proposal != "":
			indexes = append(indexes, f)
		default:
			notes = append(notes, f)
		}
	}
	var steps []hermod.DiagnosisStep
	if len(wrapped) > 0 {
		steps = append(steps, plainColumnsStep(wrapped), matchingIndexesStep(wrapped))
	}
	if len(rewrites) > 0 {
		steps = append(steps, hermod.DiagnosisStep{Kind: hermod.StepEditQuery, Best: len(steps) == 0,
			Title:    "Rewrite the condition so an index can serve it",
			Detail:   "The rewritten condition returns the same rows and uses an index the table already has. No new index is needed.",
			Findings: rewrites})
	}
	if len(indexes) > 0 {
		steps = append(steps, hermod.DiagnosisStep{Kind: hermod.StepCreateIndex, Best: len(steps) == 0,
			Title:    "Add " + plural(len(indexes), "the suggested index", "the suggested indexes"),
			Detail:   "Run it on the database yourself; Hermod never runs it for you. " + concurrentlyNote,
			Findings: indexes})
	}
	if len(notes) > 0 {
		steps = append(steps, hermod.DiagnosisStep{Kind: hermod.StepNote, Title: "Also in the plan", Findings: notes})
	}
	if len(steps) == 0 && s.read.Verdict != "" {
		steps = append(steps, hermod.DiagnosisStep{Kind: hermod.StepCheckDatabase, Title: "Look at what the database was busy with",
			Detail: "The plan is not what made it slow: " + strings.TrimSuffix(strings.TrimSpace(s.read.Verdict), ".") +
				". The source's Diagnosis tab shows the locks and long queries on it right now."})
	}
	return steps
}

const concurrentlyNote = "CONCURRENTLY does not lock the table, but it cannot run inside a transaction, so run each statement on its own."

func plainColumnsStep(wrapped []hermod.PlanFinding) hermod.DiagnosisStep {
	return hermod.DiagnosisStep{Kind: hermod.StepEditQuery, Best: true,
		Title: plural(len(wrapped), "Compare the plain column", "Compare the plain columns"),
		Detail: fmt.Sprintf("The query compares %s instead of %s, so the database reads every row of %s "+
			"and computes it for each, and the indexes it has cannot help. Clean the values once, when they are written, "+
			"and compare the %s as they are.",
			exprsText(wrapped), plural(len(wrapped), "the column itself", "the columns themselves"), tablesText(wrapped),
			plural(len(wrapped), "column", "columns"))}
}

func matchingIndexesStep(wrapped []hermod.PlanFinding) hermod.DiagnosisStep {
	return hermod.DiagnosisStep{Kind: hermod.StepCreateIndex, Alternative: true,
		Title: plural(len(wrapped), "Add an index that matches the query",
			fmt.Sprintf("Add %d indexes that match the query", len(wrapped))),
		Detail: "Each index stores the column exactly as the query compares it. " +
			"Run them on the database yourself; Hermod never runs them for you. " + concurrentlyNote,
		Findings: wrapped}
}

func timeLimitStep() hermod.DiagnosisStep {
	return hermod.DiagnosisStep{Kind: hermod.StepRaiseTimeLimit,
		Title:  "Raise the time limit only if the query is meant to be this slow",
		Detail: "A longer limit makes every message wait longer on this step. It does not make the query faster."}
}

// scans counts the plan's findings worth acting on. The plan check only
// reports a table read in full, so each one is a full table scan.
func (s *slowLookup) scans() int {
	n := 0
	for _, f := range s.read.Findings {
		if f.Severity != "ok" {
			n++
		}
	}
	return n
}

func (s *slowLookup) answeredFacts() []hermod.DiagnosisFact {
	return append([]hermod.DiagnosisFact{{Label: "Database",
		Value: "Database answered in " + s.ping.Round(time.Millisecond).String(), State: hermod.FactOK}}, s.poolFact()...)
}

func (s *slowLookup) poolFact() []hermod.DiagnosisFact {
	if s.max <= 0 {
		return nil
	}
	state := hermod.FactOK
	if s.inUse >= s.max {
		state = hermod.FactWarn
	}
	return []hermod.DiagnosisFact{{Label: "Hermod's connections", Value: fmt.Sprintf("%d of %d connections busy", s.inUse, s.max), State: state}}
}

func (s *slowLookup) details(timeout time.Duration, where string) []hermod.DiagnosisFact {
	d := []hermod.DiagnosisFact{{Label: "Time limit", Value: timeout.String()}}
	if s.answered {
		d = append(d, hermod.DiagnosisFact{Label: "Database ping", Value: s.ping.Round(time.Millisecond).String()})
	} else {
		d = append(d, hermod.DiagnosisFact{Label: "Database ping", Value: "No answer in " + pingTimeout.String()})
	}
	if s.max > 0 {
		d = append(d, hermod.DiagnosisFact{Label: "Hermod's connections", Value: fmt.Sprintf("%d of %d busy", s.inUse, s.max)})
	}
	return append(d, hermod.DiagnosisFact{Label: "Where it waited", Value: where})
}

// exprsText names the first expression the query compares, and how many
// more there are.
func exprsText(fs []hermod.PlanFinding) string {
	first := fs[0].Expr
	if first == "" {
		first = "a function of the column"
	}
	if len(fs) == 1 {
		return first
	}
	return fmt.Sprintf("%s and %d more like it", first, len(fs)-1)
}

// tablesText names the tables, in the order the plan met them.
func tablesText(fs []hermod.PlanFinding) string {
	var ts []string
	for _, f := range fs {
		if f.Table != "" && !slices.Contains(ts, f.Table) {
			ts = append(ts, f.Table)
		}
	}
	switch len(ts) {
	case 0:
		return "the table"
	case 1:
		return ts[0]
	default:
		return strings.Join(ts[:len(ts)-1], ", ") + " and " + ts[len(ts)-1]
	}
}

// plural is one when n is 1, else many.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// count is n and the noun for it: "1 full table scan", "3 full table scans".
func count(n int, one, many string) string {
	return fmt.Sprintf("%d %s", n, plural(n, one, many))
}

// sentence capitalises s and ends it with a full stop.
func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	s = strings.ToUpper(s[:1]) + s[1:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}
