// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package preflight

import (
	"fmt"
	"strings"

	"github.com/gsoultan/caduceus"
)

// pgFacts is what a PostgreSQL server says about its readiness.
type pgFacts struct {
	WALLevel                string
	MaxSlots, UsedSlots     int
	SlotExists              bool
	MaxSenders, UsedSenders int
	User                    string
	CanReplicate            bool
	Tables                  []pgTable
}

// pgTable is one table the source captures.
type pgTable struct {
	Schema, Name string
	Exists       bool
	HasKey       bool
	// Identity is pg_class.relreplident: d default, n nothing, f full,
	// i index.
	Identity string
	// LargeColumns can be stored out of line (TOAST).
	LargeColumns []string
}

func (t pgTable) label() string { return t.Schema + "." + t.Name }

func (t pgTable) quoted() string { return caduceus.Identifier{t.Schema, t.Name}.Sanitize() }

func assessPostgres(f pgFacts) Report {
	r := Report{Engine: "postgres"}
	if f.WALLevel == "logical" {
		r.add(OK, "wal_level is logical", "", "")
	} else {
		r.add(Err, "wal_level is "+f.WALLevel, "Change capture needs wal_level = logical. It takes a restart of PostgreSQL.",
			"ALTER SYSTEM SET wal_level = logical; -- then restart PostgreSQL")
	}
	used := fmt.Sprintf("%d of %d in use", f.UsedSlots, f.MaxSlots)
	switch {
	case f.SlotExists:
		r.add(OK, "Replication slot already exists", used, "")
	case f.UsedSlots >= f.MaxSlots:
		r.add(Err, "No free replication slots", used+". Hermod needs one for this source. Drop a slot nothing reads, or raise the limit (a restart).",
			fmt.Sprintf("ALTER SYSTEM SET max_replication_slots = %d; -- then restart PostgreSQL", f.MaxSlots+2))
	default:
		r.add(OK, "Free replication slots", used, "")
	}
	senders := fmt.Sprintf("%d of %d in use", f.UsedSenders, f.MaxSenders)
	if !f.SlotExists && f.UsedSenders >= f.MaxSenders {
		r.add(Err, "No free WAL senders", senders+". Each change capture stream takes one.",
			fmt.Sprintf("ALTER SYSTEM SET max_wal_senders = %d; -- then restart PostgreSQL", f.MaxSenders+2))
	} else {
		r.add(OK, "Free WAL senders", senders, "")
	}
	if f.CanReplicate {
		r.add(OK, "Role can replicate", f.User+" has REPLICATION", "")
	} else {
		r.add(Err, f.User+" cannot replicate", "Change capture needs a role with the REPLICATION attribute.",
			"ALTER ROLE "+caduceus.Identifier{f.User}.Sanitize()+" WITH REPLICATION;")
	}
	for _, t := range f.Tables {
		assessPgTable(&r, t)
	}
	return r
}

func assessPgTable(r *Report, t pgTable) {
	switch {
	case !t.Exists:
		r.add(Err, t.label()+" does not exist", "Check the name and schema in the table list.", "")
	case t.Identity == "n" || (t.Identity == "d" && !t.HasKey):
		r.add(Err, t.label()+" has no primary key",
			"Adding it to the publication makes PostgreSQL refuse UPDATE and DELETE on it, for every application. Add a primary key, or capture whole rows.",
			"ALTER TABLE "+t.quoted()+" REPLICA IDENTITY FULL;")
	case t.Identity == "d" && len(t.LargeColumns) > 0:
		r.add(Warn, t.label()+" sends partial updates",
			"REPLICA IDENTITY DEFAULT and large columns ("+strings.Join(t.LargeColumns, ", ")+"). An update that does not touch one arrives without it, and a delete carries only the key.",
			"ALTER TABLE "+t.quoted()+" REPLICA IDENTITY FULL;")
	default:
		r.add(OK, t.label()+" can be captured", "", "")
	}
}
