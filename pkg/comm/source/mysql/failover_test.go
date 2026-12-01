// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mysql

import (
	"errors"
	"testing"

	"github.com/go-mysql-org/go-mysql/mysql"
	"github.com/gsoultan/hermod"
)

func TestServerMoved(t *testing.T) {
	for _, tc := range []struct {
		name     string
		was, now string
		want     bool
	}{
		{"same server", "a", "a", false},
		{"another server", "a", "b", true},
		// A state saved before servers were recorded names none.
		{"nothing recorded", "", "b", false},
		{"identity unknown now", "a", "", false},
	} {
		if got := serverMoved(tc.was, tc.now); got != tc.want {
			t.Errorf("%s: serverMoved(%q, %q) = %v, want %v", tc.name, tc.was, tc.now, got, tc.want)
		}
	}
}

func TestServerGapIsAcceptedByTheNewServer(t *testing.T) {
	g := serverGap(mysql.Position{Name: "binlog.000007", Pos: 120}, "old-uuid", "new-uuid")
	if !errors.Is(g, hermod.ErrChangesMissing) {
		t.Fatal("a moved server is not reported as missing changes")
	}
	if g.Key() != "server:new-uuid" || g.LastRead != "binlog.000007:120 on old-uuid" || g.Fix == "" {
		t.Errorf("gap = %+v", g)
	}
}
