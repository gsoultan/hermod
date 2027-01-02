// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package sql

import (
	"errors"
	"strconv"
	"testing"

	_ "modernc.org/sqlite"
)

// ---------------------------------------------------------------------------
// Refusing to run against a schema from the future.
//
// The fingerprint next door answers "same schema or a different one" and stops
// there, because a digest has no direction. The two directions are not equally
// safe. A newer binary on an older database is the ordinary upgrade and
// autoMigrate handles it. An older binary on a database a newer one already
// migrated is the dangerous one — and it is the one that happens under
// pressure, during a rollback or a rolling upgrade running both at once.
//
// Every statement in Init is IF NOT EXISTS, so the old binary used to start
// perfectly cleanly and then read and write a schema whose shape it did not
// know, with no down migration to undo the result.
// ---------------------------------------------------------------------------

// knownSchemaFingerprint pins the DDL that currentSchemaVersion describes.
//
// This is what stops the version quietly rotting. A hand-maintained number that
// nobody remembers to change is a gate that never fires; here the fingerprint
// is computed from the DDL itself, so changing the schema fails this test and
// forces the question to be asked out loud.
//
// Last moved by: adding the ai_settings table, a vhost's saved AI connections
// and its data residency rule. currentSchemaVersion was left alone, as for
// ai_budgets below: it is a standalone table no earlier code path reads or
// writes. What a rollback costs is worth saying plainly: the previous release
// does not enforce the residency rule, so an AI step with a provider of its
// own can send data anywhere for as long as the rollback lasts, and a step
// that names a saved connection fails for want of a provider. Its DeleteVHost
// leaves a deleted vhost's settings for a later vhost of the same name; they
// hold names of secrets, never a secret.
//
// The note before that: adding the agents table, the hermod-agent installations that
// read serial and network devices for a vhost. currentSchemaVersion was left
// alone deliberately, as for ai_budgets below: it is a standalone table no
// earlier code path reads or writes, and nothing existing changed shape. A
// rollback costs the feature: the previous release has no agent service, so
// agents cannot connect and keep what they read in their own spools until the
// newer binary returns. Its DeleteVHost leaves a deleted vhost's agents for a
// later vhost of the same name; a row holds a token hash, never a token, and
// the agents it names can be deleted from the newer binary.
//
// The note before that: adding the ml_blobs table, the built-in ML engine's datasets
// and model versions, chunked. currentSchemaVersion was left alone
// deliberately, for the reasons the ml_scripts note below gives: it is a
// standalone table no earlier code path reads or writes, and nothing existing
// changed shape. The previous release has no built-in engine, so a rollback
// costs the models it trained — they cannot be scored or retrained, and their
// datasets are not listed — until the newer binary returns and finds them
// intact. As with the other ML tables, the previous release's DeleteVHost
// does not remove a vhost's blobs, so a vhost deleted during a rollback leaves
// them for a later vhost of the same name. Unlike the others they hold the
// old vhost's dataset rows, so an Administrator who deletes a vhost during a
// rollback should delete its datasets and models first.
//
// The note before that: adding the ml_schedules table (scheduled dataset refreshes
// and recommendation builds, one row each, claimed across servers like a
// training) and the ml_feedback table (what happened to recommended items).
// currentSchemaVersion was left alone deliberately, for the reasons the
// ml_scripts and ml_quotas notes below give: both are standalone tables no
// earlier code path reads or writes, and nothing existing changed shape. A
// rollback costs the features — schedules stop running, feedback is not
// recorded — not a misread of live data, and the rows are there again when the
// newer binary returns. As with ml_scripts, the previous release's DeleteVHost
// does not remove a vhost's schedules or feedback, so a vhost deleted during a
// rollback leaves them for a later vhost of the same name: a schedule names a
// database source by id, which that vhost's sources must still match before
// anything runs (internal/ml checks it on every run), and feedback holds ids
// and outcomes, never a secret.
//
// The note before that: adding the ml_jobs and ml_job_results tables, the
// asynchronous predictions, recommendations and trainings a vhost queues, and
// the results too large to keep on the job. currentSchemaVersion was left
// alone deliberately, for the reasons the ml_scripts note below gives: both are
// standalone tables no earlier code path reads or writes. A rollback costs the
// feature: jobs still queued are not run, and their callbacks are not sent,
// until the newer binary returns and its runner picks them up. As with the
// other ML tables, the previous release's DeleteVHost does not remove a
// vhost's jobs, so a vhost deleted during a rollback leaves them, requests and
// results included, for a later vhost of the same name until they expire
// seven days after they were made; the newer binary's purge removes them then.
//
// The note before that: adding scoring to ml_models, whether a trained model is
// scored by the ML worker or in-process. currentSchemaVersion was left alone
// deliberately, for the reason the retrain note below gives: the column is
// nullable, and the previous release names its ml_models columns in both
// directions, so it neither reads nor clears it. A rollback keeps every model
// callable and scores them all on the worker, which is what the column's NULL
// means anyway, until the newer binary returns with the setting intact.
//
// The note before that: adding the ml_scripts table, the custom training
// scripts a vhost holds, one row per version. currentSchemaVersion was left
// alone deliberately, for the reasons the ml_models note below gives: it is a
// standalone table no earlier code path reads or writes, and a rollback costs
// the feature (custom training), not a misread of live data. As with ml_models,
// the previous release's DeleteVHost does not remove a vhost's scripts, so a
// vhost deleted during a rollback leaves them for a later vhost of the same
// name; they hold code and who saved it, never a secret.
//
// The note before that: adding the ml_quotas table, the machine-learning
// limits an Administrator sets on a vhost. currentSchemaVersion was left alone,
// for the same reasons as ml_models below: a standalone table no earlier code
// path reads or writes. A rollback costs only the enforcement — the previous
// release ignores the quotas — and a vhost deleted during one leaves its row
// for a later vhost of the same name, which can only limit that vhost, never
// grant it anything.
//
// The note before that: adding the ml_prediction_logs table, the sampled and
// masked predictions a model logs when its monitoring turns logging on.
// currentSchemaVersion was left alone deliberately: it is a standalone table no
// earlier code path reads or writes, and the setting that fills it lives in
// ml_models' JSON spec, which the previous release decodes into a struct
// without it. A rollback stops the logging (and saving a model from the older
// binary drops the setting, so logging stays off until it is set again); the
// rows already written are left for the newer binary's retention sweep. That is
// a lost feature, not a misread of live data.
//
// The note before that: adding the ai_budgets and ai_usage tables, a vhost's AI
// spending limits and what it has spent per month. currentSchemaVersion was
// left alone, as for ml_models: both are standalone tables no earlier code path
// reads or writes. What a rollback costs is the feature, and it is worth
// saying plainly what that means: the previous release does not enforce the
// limits or the kill switch, and does not count the calls it makes, so a vhost
// can spend past its budget for as long as the rollback lasts. Its DeleteVHost
// also leaves a deleted vhost's budget and usage for a later vhost of the same
// name; they hold limits and counters, never a secret.
//
// The note before that: adding retrain, retrain_status, training_owner and
// training_until to ml_models, a trained model's retrain policy, what its last
// retraining did, and the claim one Hermod holds while it trains the model.
// currentSchemaVersion was left alone deliberately. All four are nullable, and
// the previous release names its ml_models columns in both directions: its
// insert and its update of a definition set a fixed list that does not mention
// them, and its reads select a fixed list that does not read them. So a
// rollback keeps every model callable and trainable and simply stops
// retraining on a schedule — nothing in it reads a policy — until the newer
// binary returns, with the policies still there.
//
// The note before that: adding the ml_models table, the models a vhost can call from
// the Predict node and the serving endpoints. currentSchemaVersion was left
// alone deliberately, for the reasons the vhost_secrets note below gives: it is
// a standalone table no earlier code path reads or writes, and a rollback costs
// the feature, not a misread of live data. One difference: the previous
// release's DeleteVHost does not remove a vhost's models, so a vhost deleted
// during a rollback leaves them for a later vhost of the same name. They name
// only a server address and a secret name, never a secret's value, and the
// secret they name was deleted with the vhost.
//
// The note before that: adding the vhost_secrets table, the secrets a vhost holds for
// its own workflows. currentSchemaVersion was left alone deliberately.
//
// It is a standalone table: no earlier code path reads or writes it, nothing
// existing changed shape, and no foreign key points at it. The previous release
// would not misread it; it would not look at it. What a rollback costs is the
// feature: secret("NAME") stops finding a vhost's own secrets and reads the
// global manager only, so a workflow that depends on one resolves it as empty
// until the newer binary returns. That is the loss any rollback past a feature
// carries, not a misread of live data, and refusing start-up would block
// exactly the rollback the version exists to keep safe.
//
// The note before that: adding cpu_cores, memory_total_bytes, memory_used_bytes,
// storage_total_bytes and storage_used_bytes to workers, so the dashboard and
// the workers page can say how big a machine is and not only how busy it is.
// currentSchemaVersion was left alone deliberately.
//
// All five are nullable, and the previous release names its columns in both
// directions on this table: ListWorkers and GetWorker select a fixed list that
// does not mention them, CreateWorker inserts a fixed list that does not
// mention them, and UpdateWorkerHeartbeat sets a fixed list that does not
// mention them. So a rollback keeps registering workers and keeps updating
// last_seen, cpu_usage and memory_usage — the worker still shows online with
// live utilisation — and simply stops refreshing the capacity columns, which
// hold whatever this release last wrote. Cores and installed memory do not
// change on a machine that is still the same machine, so that reading is stale
// only if a host is resized mid-rollback, and it heals on roll-forward. No code
// path requires these columns to be populated: zero reads as "did not say"
// everywhere, by design.
//
// The note before that: adding after_hash and after_blob to message_trace_steps, so a
// payload is stored once per message and compressed instead of once per step in
// plain JSON. currentSchemaVersion was left alone deliberately, and this one is
// closer to the line than the others below, so the reasoning is worth spelling
// out.
//
// The previous release names its columns in both directions. Its
// RecordTraceStep inserts a fixed list that does not mention the two new
// columns, both of which are nullable, so it keeps writing after_data and this
// release reads that path unchanged — there is no backfill and no rewrite of
// the largest table in the database. Its GetMessageTrace selects a fixed list
// that does not mention them either, so it still runs.
//
// What it does not do is see the payloads this release wrote: they are in
// after_blob, and the old binary reads after_data, which is NULL on those rows.
// So a rollback shows blank payloads for the traces the newer binary recorded,
// and they come back when it returns — the same shape as the dashboard_history
// note below, a gap in a diagnostic view that heals on roll-forward, not a
// misread of live data. Nothing else reads this table, no foreign key points at
// it, and tracing is off by default (TraceSampleRate 0), so the gap only exists
// where someone deliberately turned it on.
//
// That is not the direction the version exists to block. The bump to 2 below
// was for a release that would *fail* every trace read and write; refusing
// start-up is right for that and wrong for this, because it would refuse
// exactly the rollback it is meant to make safe.
//
// The note before that: adding created_at to workflows, sources, sinks, users, vhosts,
// workers and plugins — the key each of those lists sorts and pages on.
// currentSchemaVersion was left alone deliberately. The previous release names
// its columns in both directions on all seven tables — every Create inserts a
// fixed list that does not include created_at, and the matching List and Get
// queries select a fixed list that does not read it — so it writes rows with a
// NULL there and is otherwise unaffected. Nothing existing changed shape, and
// autoMigrate only ever adds columns, so the columns survive the rollback and
// this release's Init backfills the NULLs the older one left when it returns. A
// bump here would refuse exactly the rollback it is meant to keep safe.
//
// The note before that: narrowing message_trace_steps (dropping the write-only
// id and the duplicated before_data) and adding the message_traces parent
// table. currentSchemaVersion was bumped to 2 for that one, because it is the
// dangerous direction the version exists to block. That release's
// RecordTraceStep inserts id and before_data by name, and its GetMessageTrace
// selects before_data. Both columns are gone after that migration, so an older
// binary rolled back onto the database would fail every trace write and every
// trace read — not degrade, fail. Refusing to start is the correct outcome.
//
// The earlier note, still true of the change it describes: adding the
// dashboard_history table, then narrowing it to drop the surrogate id column
// before it shipped, left currentSchemaVersion alone deliberately. The question this gate asks is whether the previous
// release would *misread* the result, and it would not: dashboard_history is a
// standalone table no earlier code path reads or writes, nothing existing
// changed shape, and no foreign key points at it. A rollback leaves the table
// unpopulated — a gap in a chart that fills itself in when the newer binary
// returns — so bumping the version would buy nothing and cost a refused
// start-up during exactly the rollback it was supposed to make safe.
//
// dead_letters is the same case: a standalone table only the dead letter page
// reads. A rollback stops adding to it and leaves the rows it has.
//
// Grouping repeated failures added record_key, failure_count and
// first_failed_at to it, and left the version alone for the same reason. An
// older binary does not select the new columns and inserts rows without them,
// which is exactly a row from before grouping: the newer binary folds those
// into their groups when it returns. Its "All" filter would also list the
// rows marked merged, under a status it does not name; a display oddity, not
// a misread. The same change added workflows.dead_letter_key_fields, which an
// older binary neither selects nor writes: its UPDATE leaves the column as it
// was, so a rollback keeps the setting for when the newer binary returns.
//
// message_trace_steps.diagnosis, a failed step's diagnosis laid out, left the
// version alone too: it is nullable, an older binary neither selects nor
// writes it, and its rows read as steps without one, which the Runs tab
// already shows as the error text.
//
// message_trace_steps.pictures, what a browser robot saw, left it alone for
// the same reason: nullable, and an older binary neither selects nor writes it.
//
// workflow_errors, the problems Activity › Errors lists, left it alone as
// well: it is a new table an older binary never reads or writes, and it is a
// summary of failures whose messages live elsewhere (dead letters, runs).
// After a rollback the table simply stops growing, and the newer binary
// carries on counting into it when it returns.
//
// workflows.on_failure and workflows.halt left it alone too. An older binary
// never reads or writes either column: its saves leave the choice as it was,
// and it runs the workflow by dead_letters, which the editor keeps true for
// "pause". So after a rollback a paused workflow parks failures instead of
// pausing, and its banner is not shown, until the newer binary returns.
const knownSchemaFingerprint = "431762de34394d028a753c3a620d0faef7c0ecd43ded55af54ee8e34e46ce5b1"

func TestSchemaVersionIsReconsideredWhenTheSchemaChanges(t *testing.T) {
	if got := SchemaFingerprint(); got != knownSchemaFingerprint {
		t.Fatalf("the schema changed.\n"+
			"  fingerprint now: %s\n"+
			"  pinned here:     %s\n"+
			"  currentSchemaVersion is %d\n\n"+
			"Decide which kind of change this is, then update this test:\n"+
			"  - Could the previous release still read and write the result correctly?\n"+
			"    Then leave currentSchemaVersion alone and update knownSchemaFingerprint.\n"+
			"  - Would it misread it — a new table it does not populate, a column it\n"+
			"    would leave empty that this release requires? Then bump\n"+
			"    currentSchemaVersion as well, so a rollback onto this database is\n"+
			"    refused instead of silently corrupting it.",
			got, knownSchemaFingerprint, currentSchemaVersion)
	}
}

func TestInitRecordsTheSchemaVersion(t *testing.T) {
	ctx := t.Context()
	db := newMigrationDB(t)
	s := NewSQLStorage(db, "sqlite").(*sqlStorage)

	if err := s.Init(ctx); err != nil {
		t.Fatalf("Init: %v", err)
	}

	got, err := s.GetSetting(ctx, SchemaVersionKey)
	if err != nil {
		t.Fatalf("reading the recorded version: %v", err)
	}
	if got != strconv.Itoa(currentSchemaVersion) {
		t.Errorf("recorded schema version is %q, want %q", got, strconv.Itoa(currentSchemaVersion))
	}
}

// The property this exists for.
func TestInitRefusesADatabaseMigratedByANewerRelease(t *testing.T) {
	ctx := t.Context()
	db := newMigrationDB(t)
	s := NewSQLStorage(db, "sqlite").(*sqlStorage)

	if err := s.Init(ctx); err != nil {
		t.Fatalf("first Init: %v", err)
	}
	// A newer release has been here.
	if err := s.saveSetting(ctx, SchemaVersionKey, strconv.Itoa(currentSchemaVersion+1)); err != nil {
		t.Fatalf("simulating a newer schema: %v", err)
	}

	err := s.Init(ctx)
	if err == nil {
		t.Fatal("Init succeeded against a database a newer release had migrated\n" +
			"every statement it runs is IF NOT EXISTS, so it starts cleanly and then reads " +
			"and writes a schema it does not know the shape of — with no down migration to " +
			"undo whatever it does")
	}
	if !errors.Is(err, ErrSchemaFromTheFuture) {
		t.Errorf("refused with %v, which does not wrap ErrSchemaFromTheFuture; a caller "+
			"cannot tell this apart from a corrupt database", err)
	}
}

// Every deployment upgrading to this release has a database with tables and no
// recorded version. Refusing them would turn an upgrade into an outage.
func TestADatabasePredatingTheVersionCheckIsAdopted(t *testing.T) {
	ctx := t.Context()
	db := newMigrationDB(t)
	s := NewSQLStorage(db, "sqlite").(*sqlStorage)

	if err := s.Init(ctx); err != nil {
		t.Fatalf("first Init: %v", err)
	}
	// Put it back the way a release before this check would have left it: a
	// fingerprint recorded, but no version.
	if err := s.saveSetting(ctx, SchemaVersionKey, ""); err != nil {
		t.Fatalf("clearing the version: %v", err)
	}

	if err := s.Init(ctx); err != nil {
		t.Fatalf("Init refused a database that predates the version check: %v", err)
	}
	if got, _ := s.GetSetting(ctx, SchemaVersionKey); got != strconv.Itoa(currentSchemaVersion) {
		t.Errorf("the adopted database records version %q, want %q", got,
			strconv.Itoa(currentSchemaVersion))
	}
}

// An unreadable version is not evidence of anything. Refusing to start over a
// value nobody can parse would be an outage caused by the guard rather than by
// the thing it guards against.
func TestAnUnparseableVersionDoesNotStopStartup(t *testing.T) {
	ctx := t.Context()
	db := newMigrationDB(t)
	s := NewSQLStorage(db, "sqlite").(*sqlStorage)

	if err := s.Init(ctx); err != nil {
		t.Fatalf("first Init: %v", err)
	}
	if err := s.saveSetting(ctx, SchemaVersionKey, "not-a-number"); err != nil {
		t.Fatalf("writing a bad version: %v", err)
	}

	if err := s.Init(ctx); err != nil {
		t.Errorf("Init refused to start over an unparseable version: %v", err)
	}
}

// A failed migration must not record a version it never reached — that would
// lock out the very binary able to finish the job.
func TestAFailedMigrationLeavesTheVersionAlone(t *testing.T) {
	ctx := t.Context()
	db := newMigrationDB(t)
	s := NewSQLStorage(db, "sqlite").(*sqlStorage)

	if err := s.Init(ctx); err != nil {
		t.Fatalf("first Init: %v", err)
	}
	if err := s.saveSetting(ctx, SchemaVersionKey, ""); err != nil {
		t.Fatalf("clearing the version: %v", err)
	}
	probeWithRow(t, db)

	// A column the database will refuse to add.
	withProbeTable(t, `CREATE TABLE IF NOT EXISTS mig_probe (
		id TEXT PRIMARY KEY,
		required TEXT NOT NULL
	)`)

	if err := s.Init(ctx); err == nil {
		t.Fatal("Init succeeded despite an impossible column")
	}

	if got, _ := s.GetSetting(ctx, SchemaVersionKey); got != "" {
		t.Errorf("a version (%q) was recorded after a migration that failed; the database "+
			"would claim a schema it never applied, and an older binary would be refused "+
			"for an upgrade that never happened", got)
	}
}
