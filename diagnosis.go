// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package hermod

import "errors"

// Diagnosis is what Hermod found about why a step failed, laid out for the
// person who has to fix it: what happened, the evidence, and what to do.
//
// A diagnosed error used to be one string. A DB Lookup that timed out on a
// slow query read as a single 2,600-character sentence -- the verdict, the
// ping, the pool, five index proposals and the driver's cause joined by
// colons -- on the Runs tab and the dead letters page alike, with no way to
// copy one CREATE INDEX on its own. The diagnosis now travels beside the
// error (see Diagnosed), is stored with the trace step and the dead letter,
// and the UI lays it out. The error's own text is unchanged, for logs.
//
// It never holds query text or row values: table and column names, index
// names, and SQL that Hermod proposes for a person to review and run.
type Diagnosis struct {
	// Kind says which diagnosis this is; see the Diagnosis* constants.
	Kind string `json:"kind"`
	// Headline is what happened, in a few words.
	Headline string `json:"headline"`
	// Summary is one or two sentences under the headline.
	Summary string `json:"summary,omitempty"`
	// Facts are the evidence, each with whether it is fine or not.
	Facts []DiagnosisFact `json:"facts,omitempty"`
	// Steps are what to do, in the order worth trying.
	Steps []DiagnosisStep `json:"steps,omitempty"`
	// Details are the figures behind the facts, for whoever wants them.
	Details []DiagnosisFact `json:"details,omitempty"`
}

// Diagnosis kinds.
const (
	// DiagnosisSlowQuery: the query ran past its time limit while the
	// database was answering, so the query itself is what was slow.
	DiagnosisSlowQuery = "slow_query"
	// DiagnosisLockWait: the query was waiting on a lock another session held.
	DiagnosisLockWait = "lock_wait"
	// DiagnosisNoAnswer: the database did not answer a ping either.
	DiagnosisNoAnswer = "no_answer"
	// DiagnosisConnectionLost: the connection was closed under the query, and
	// a new one did not help or could not safely be tried.
	DiagnosisConnectionLost = "connection_lost"
)

// Fact states.
const (
	FactOK   = "ok"
	FactWarn = "warn"
	FactErr  = "err"
)

// DiagnosisFact is one piece of evidence: "Database ping", "answered in 3ms".
type DiagnosisFact struct {
	Label string `json:"label"`
	Value string `json:"value"`
	// State is FactOK, FactWarn or FactErr; empty when it is neither.
	State string `json:"state,omitempty"`
}

// Step kinds: what the UI offers to do about a step.
const (
	// StepEditQuery: change the step's query.
	StepEditQuery = "edit_query"
	// StepCreateIndex: run the proposed SQL on the database.
	StepCreateIndex = "create_index"
	// StepRaiseTimeLimit: change the step's time limit.
	StepRaiseTimeLimit = "raise_time_limit"
	// StepEndLock: end the transaction holding a lock.
	StepEndLock = "end_lock"
	// StepCheckDatabase: look at the database itself.
	StepCheckDatabase = "check_database"
	// StepNote: something to know, with nothing to press.
	StepNote = "note"
)

// DiagnosisStep is one thing to do about a failure.
type DiagnosisStep struct {
	// Kind is one of the Step* constants.
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	// Best marks the fix worth doing first when there is a choice.
	Best bool `json:"best,omitempty"`
	// Alternative marks a step that is another way to the same end as the
	// one before it, rather than a further step.
	Alternative bool `json:"alternative,omitempty"`
	// Findings are the query-plan findings this step acts on, each with
	// its own SQL to copy.
	Findings []PlanFinding `json:"findings,omitempty"`
}

// PlanFinding is one thing a query's plan shows, with the change it proposes.
// It mirrors the query-plan check's findings, so a diagnosis carries them
// without the engine depending on the advisor.
type PlanFinding struct {
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
	// Table is "schema.name".
	Table  string `json:"table,omitempty"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	// Expr is the expression the query compares instead of a column, as
	// PostgreSQL prints it, when that is the finding.
	Expr string `json:"expr,omitempty"`
	// Defeats are existing indexes the query cannot use as it is written,
	// as "name on column".
	Defeats []string `json:"defeats,omitempty"`
	// Proposal is SQL for a person to review and run. Hermod never runs it.
	Proposal string `json:"proposal,omitempty"`
	// Rewrite is a condition meaning the same as the query's that an
	// existing index can serve.
	Rewrite string `json:"rewrite,omitempty"`
}

// Diagnosed is an error with a Diagnosis beside it. Its text is the wrapped
// error's, so logs and existing callers see what they always saw; errors.Is
// and errors.As see through it.
type Diagnosed struct {
	Err       error
	Diagnosis *Diagnosis
}

func (d *Diagnosed) Error() string {
	if d.Err != nil {
		return d.Err.Error()
	}
	if d.Diagnosis != nil {
		return d.Diagnosis.Headline
	}
	return "diagnosed failure"
}

func (d *Diagnosed) Unwrap() error { return d.Err }

// DiagnosisMetadataKey is the metadata key under which a parked message keeps
// the diagnosis of the failure that parked it, as JSON, for the dead letters
// page. A replay removes it with the other failure marks.
const DiagnosisMetadataKey = "_hermod_diagnosis"

// DiagnosisOf returns the diagnosis err carries anywhere in its chain, or nil.
func DiagnosisOf(err error) *Diagnosis {
	if d, ok := errors.AsType[*Diagnosed](err); ok {
		return d.Diagnosis
	}
	return nil
}
