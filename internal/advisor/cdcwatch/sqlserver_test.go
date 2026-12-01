// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package cdcwatch

import (
	"strings"
	"testing"
)

func msBase() msSnapshot {
	return msSnapshot{CDCEnabled: true, LogReuseWait: "NOTHING", LogUsedBytes: 2 * gb, LogSizeBytes: 80 * gb,
		JobKnown: true, JobExists: true, JobRunning: true, RetentionMinutes: 4320}
}

func captureJobHolder(t *testing.T, r Report) Holder {
	t.Helper()
	for _, h := range r.Holders {
		if h.Kind == KindCaptureJob {
			return h
		}
	}
	t.Fatalf("no capture job holder in %+v", r.Holders)
	return Holder{}
}

// The SQL Server version of a slot nobody reads: with the capture job
// stopped the transaction log cannot be reused (log_reuse_wait_desc =
// REPLICATION) and grows until the disk is full.
func TestSQLServerStoppedCaptureJobHoldsTheLog(t *testing.T) {
	s := msBase()
	s.JobRunning, s.LogReuseWait, s.LogUsedBytes = false, "REPLICATION", 71*gb
	h := captureJobHolder(t, assessSQLServer(s, Input{}))
	if h.State != StateStopped || h.Status != StatusErr || !h.Alert {
		t.Fatalf("got %s/%s alert %v", h.State, h.Status, h.Alert)
	}
	if h.HeldBytes != 71*gb || h.Fix != startCaptureSQL {
		t.Errorf("held %d fix %q", h.HeldBytes, h.Fix)
	}
	if !strings.Contains(h.Reason, "transaction log") {
		t.Errorf("reason = %q", h.Reason)
	}
}

func TestSQLServerStoppedJobWithoutLogPressureIsAWarning(t *testing.T) {
	s := msBase()
	s.JobRunning = false
	h := captureJobHolder(t, assessSQLServer(s, Input{}))
	if h.Status != StatusWarn || !h.Alert || h.HeldBytes != -1 {
		t.Fatalf("got %s alert %v held %d", h.Status, h.Alert, h.HeldBytes)
	}
}

func TestSQLServerRunningJobIsFine(t *testing.T) {
	h := captureJobHolder(t, assessSQLServer(msBase(), Input{}))
	if h.Status != StatusOK || h.Alert {
		t.Fatalf("got %s alert %v", h.Status, h.Alert)
	}
}

func TestSQLServerMissingCaptureJob(t *testing.T) {
	s := msBase()
	s.JobExists, s.JobRunning = false, false
	h := captureJobHolder(t, assessSQLServer(s, Input{}))
	if h.Status != StatusErr || !strings.Contains(h.Fix, "sp_cdc_add_job") {
		t.Fatalf("got %s fix %q", h.Status, h.Fix)
	}
}

// Without msdb Hermod cannot tell whether the job runs; it must say so, and
// not report a stopped job it did not see.
func TestSQLServerWithoutMsdbSaysWhatIsMissing(t *testing.T) {
	s := msBase()
	s.JobKnown, s.Limited, s.LogReuseWait = false, "no msdb", "REPLICATION"
	r := assessSQLServer(s, Input{})
	h := captureJobHolder(t, r)
	if h.State == StateStopped || h.Alert {
		t.Fatalf("reported %s alert %v without seeing the job", h.State, h.Alert)
	}
	if r.Limited == "" {
		t.Error("the missing grant is not reported")
	}
}

func TestSQLServerCaptureInstanceNoHermodFlowReads(t *testing.T) {
	s := msBase()
	s.Instances = []msInstance{
		{Name: "dbo_orders", Schema: "dbo", Table: "orders", ChangeTableBytes: 1 << 20},
		{Name: "dbo_invoices_legacy", Schema: "dbo", Table: "invoices", ChangeTableBytes: 3 * gb},
	}
	owners := Owners{Tables: map[string][]Owner{"dbo.orders": {{SourceID: "s", WorkflowID: "w", WorkflowName: "Sales"}}}}
	r := assessSQLServer(s, Input{Owners: owners})
	read := holderNamed(t, r, "dbo_orders")
	if read.Status != StatusOK || !read.Hermod {
		t.Errorf("an instance a Hermod flow reads: %+v", read)
	}
	other := holderNamed(t, r, "dbo_invoices_legacy")
	if other.Status != StatusWarn || other.Alert {
		t.Errorf("another program may read it, so it is a look, not an alert: %s alert %v", other.Status, other.Alert)
	}
	want := "EXEC sys.sp_cdc_disable_table @source_schema = N'dbo', @source_name = N'invoices', @capture_instance = N'dbo_invoices_legacy';"
	if other.Fix != want {
		t.Errorf("fix = %q", other.Fix)
	}
}

// A source configured with a bare table name captures dbo.<name>.
func TestSQLServerBareTableNameMeansDbo(t *testing.T) {
	s := msBase()
	s.Instances = []msInstance{{Name: "dbo_orders", Schema: "dbo", Table: "Orders"}}
	owners := Owners{Tables: map[string][]Owner{"orders": {{SourceID: "s"}}}}
	if h := holderNamed(t, assessSQLServer(s, Input{Owners: owners}), "dbo_orders"); !h.Hermod {
		t.Fatalf("not matched: %+v", h)
	}
}

func TestSQLServerCDCOff(t *testing.T) {
	r := assessSQLServer(msSnapshot{}, Input{})
	if len(r.Holders) != 0 || len(r.Notes) == 0 {
		t.Fatalf("got %+v", r)
	}
}
