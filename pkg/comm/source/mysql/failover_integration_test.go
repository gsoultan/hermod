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

package mysql

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
)

// A binlog position names a file and an offset on one server. After a
// failover the new primary has files of its own, often with the same names,
// so the saved position either does not exist there or, worse, points into
// unrelated events: the source resumed and silently skipped or misread
// whatever happened around the switch. The source now remembers which server
// it was reading and stops, as for a purged binlog, when that changes.
//
// The failover is simulated by a saved state naming another server: a real
// one needs two servers, and what the source sees is the same. The state names
// no GTIDs: with them the source goes on by itself (gtid_integration_test.go).
func TestAMovedServerStopsTheSourceUntilAccepted(t *testing.T) {
	dsn, db, table := requireMySQL(t)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	first := NewMySQLSource(dsn, true)
	if err := first.init(ctx); err != nil {
		t.Fatalf("init: %v", err)
	}
	state := first.GetState()
	_ = first.Close()
	here := state["server"]
	if here == "" {
		t.Fatalf("the source did not record which server it reads: state %v", state)
	}

	delete(state, gtidSetKey)
	state["server"] = "3E11FA47-71CA-11E1-9E33-C80AA9429562"
	moved := NewMySQLSource(dsn, true)
	moved.SetState(state)
	t.Cleanup(func() { _ = moved.Close() })
	_, err := moved.Read(ctx)
	var gap *hermod.ChangesMissing
	if !errors.As(err, &gap) || !errors.Is(err, hermod.ErrChangesMissing) {
		t.Fatalf("a restart on another server returned %v, want ErrChangesMissing", err)
	}
	if gap.Key() != "server:"+here {
		t.Errorf("gap accepted by %q, want server:%s", gap.Key(), here)
	}

	accepted := NewMySQLSource(dsn, true)
	accepted.SetState(state)
	accepted.SetAcceptedGap(gap.Key())
	t.Cleanup(func() { _ = accepted.Close() })
	if err := accepted.init(ctx); err != nil {
		t.Fatalf("after the move was accepted: %v", err)
	}
	time.Sleep(2 * time.Second)
	insertRow(t, db, table, 1, "written on the new server")
	readCtx, readCancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer readCancel()
	if rows := readOurRows(readCtx, accepted, table, 1); len(rows) == 0 {
		t.Fatal("after the move was accepted the source delivered nothing")
	}
	if got := accepted.GetState()["server"]; got != here {
		t.Errorf("state names server %q after accepting, want %q", got, here)
	}
}
