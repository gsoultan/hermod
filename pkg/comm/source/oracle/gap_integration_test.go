// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

//go:build integration

package oracle

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
)

// purgeRedo makes the redo up to now unreadable, as a backup job does: it
// switches through every online group, then deletes the archived copies.
//
// Deleting them takes RMAN as SYSDBA on the server, which no SQL connection
// can do, so the command to run is handed in:
//
//	ORACLE_PURGE_CMD="docker exec oracle bash -c \"echo 'delete noprompt archivelog all;' | rman target /\""
func purgeRedo(t *testing.T) {
	t.Helper()
	cmd, rootDSN := os.Getenv("ORACLE_PURGE_CMD"), os.Getenv("ORACLE_ROOT_DSN")
	if cmd == "" || rootDSN == "" {
		t.Skip("set ORACLE_PURGE_CMD and ORACLE_ROOT_DSN to delete archived redo")
	}
	root, err := sql.Open("oracle", rootDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	var groups int
	if err := root.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM V$LOG").Scan(&groups); err != nil {
		t.Fatal(err)
	}
	for range groups + 1 {
		lmExec(t, root, "ALTER SYSTEM ARCHIVE LOG CURRENT")
	}
	lmExec(t, root, "ALTER SYSTEM CHECKPOINT")
	if out, err := exec.CommandContext(t.Context(), "sh", "-c", cmd).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", cmd, err, out)
	}
}

func lmReadGap(t *testing.T, src *OracleSource) *hermod.ChangesMissing {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	msg, err := src.Read(ctx)
	var gap *hermod.ChangesMissing
	if !errors.As(err, &gap) {
		t.Fatalf("Read = %v, %v; want ChangesMissing: the redo was deleted", msg, err)
	}
	return gap
}

// A backup that deleted archived redo before Hermod mined it used to fail
// every read with an error that told the reader to reset the source's state
// by hand, reported as a source that would not reconnect.
func TestLogMinerReportsRedoDeletedBeforeItWasMined(t *testing.T) {
	dsn, db := requireLMOracle(t)
	type target struct{ name, dsn, table, pdb string }
	targets := []target{{"connected to the PDB", dsn, "HLM_GAP", ""}}
	if root := os.Getenv("ORACLE_ROOT_DSN"); root != "" {
		targets = append(targets, target{"connected to CDB$ROOT", root, "HERMOD.HLM_GAP", "FREEPDB1"})
	}
	for _, tc := range targets {
		t.Run(tc.name, func(t *testing.T) {
			makeLMTable(t, db, "HLM_GAP")
			first := newLMSource(tc.dsn, tc.table, tc.pdb, false)
			primeLM(t, first)
			lmExec(t, db, "INSERT INTO HLM_GAP VALUES (1, 'before', 1, NULL)")
			lmRead(t, first, 1)
			state := first.GetState()
			_ = first.Close()

			lmExec(t, db, "INSERT INTO HLM_GAP VALUES (2, 'lost', 1, NULL)")
			purgeRedo(t)

			second := newLMSource(tc.dsn, tc.table, tc.pdb, false)
			second.SetState(state)
			gap := lmReadGap(t, second)
			last, _ := strconv.ParseUint(gap.LastRead, 10, 64)
			oldest, _ := strconv.ParseUint(gap.OldestKept, 10, 64)
			if gap.Engine != "oracle" || last == 0 || oldest <= last {
				t.Errorf("gap = %+v; want engine oracle and an oldest SCN past the last read", gap)
			}
			if gap.LastReadAt.IsZero() || time.Since(gap.OldestKeptAt).Abs() > 10*time.Minute {
				t.Errorf("gap times = %v to %v; want recent times", gap.LastReadAt, gap.OldestKeptAt)
			}
			// More redo goes while a person decides; it is still this gap.
			purgeRedo(t)
			if again := lmReadGap(t, second); again.Key() != gap.Key() {
				t.Errorf("the same gap changed key from %q to %q", gap.Key(), again.Key())
			}
			_ = second.Close()

			third := newLMSource(tc.dsn, tc.table, tc.pdb, false)
			third.SetState(state)
			third.SetAcceptedGap(gap.Key())
			t.Cleanup(func() { _ = third.Close() })
			lmExec(t, db, "INSERT INTO HLM_GAP VALUES (3, 'after', 1, NULL)")
			got := lmRead(t, third, 1)
			if after := string(got[0].After()); !strings.Contains(after, `"ID":3`) {
				t.Errorf("after accepting the gap read %s, want row 3", after)
			}
		})
	}
}
