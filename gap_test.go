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

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// A gap must be recognisable after any amount of wrapping, so the engine
// can stop on it instead of reconnecting as if the source were down, and
// its text must say what was lost and between when.
func TestChangesMissingIsRecognisedThroughWrapping(t *testing.T) {
	from := time.Date(2026, 11, 27, 18, 2, 0, 0, time.UTC)
	to := time.Date(2026, 11, 30, 7, 40, 0, 0, time.UTC)
	gap := &ChangesMissing{Engine: "sqlserver", Table: "dbo.orders", LastRead: "0000002A000001F00003", OldestKept: "0000003B000000100001",
		LastReadAt: from, OldestKeptAt: to, Cause: "SQL Server's cleanup job removed them"}
	err := fmt.Errorf("poll: %w", gap)
	if !errors.Is(err, ErrChangesMissing) {
		t.Fatal("a wrapped ChangesMissing is not ErrChangesMissing")
	}
	var got *ChangesMissing
	if !errors.As(err, &got) || got.Table != "dbo.orders" {
		t.Fatalf("errors.As = %+v", got)
	}
	for _, want := range []string{"dbo.orders", "0000002A000001F00003", "0000003B000000100001", "cleanup job"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q does not say %q", err.Error(), want)
		}
	}
}

// A lost PostgreSQL slot has no oldest kept position of its own; what is
// reported is the WAL head, which moves on every retry. Keying alerts and
// acceptance on it alerted on every retry and could never be accepted.
func TestAGapIsKeyedOnItsAcceptValue(t *testing.T) {
	sqlServer := &ChangesMissing{OldestKept: "0000003B"}
	if got := sqlServer.Key(); got != "0000003B" {
		t.Errorf("Key() = %q, want the oldest kept position", got)
	}
	lostSlot := &ChangesMissing{OldestKept: "0/3A0001", Accept: "0/1F0000"}
	if got := lostSlot.Key(); got != "0/1F0000" {
		t.Errorf("Key() = %q, want the Accept value", got)
	}
}
