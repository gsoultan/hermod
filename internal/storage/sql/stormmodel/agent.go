// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package stormmodel declares the platform tables that storm generates the
// database access for. Hermod still creates and migrates these tables itself
// (internal/storage/sql/queries.go); a model here describes the table as it
// already is, so generated code reads and writes rows Hermod saved before.
package stormmodel

import (
	"time"

	"github.com/gsoultan/storm/v2"
)

// Agent is one row of the agents table: one hermod-agent installation.
//
// Every column but id is nullable in the table, so every field but ID is a
// pointer: a model that claimed NOT NULL would make a row with a NULL in it
// unreadable, and the table does not forbid one.
//
// Two differences from the table are storm's type mapping, not the table's
// shape, and neither changes what is read or written. storm names a time.Time
// column timestamptz, and the table's are timestamp without time zone: the
// value is bound as UTC and read back as UTC, under any server TimeZone
// (TestAgentsSavedBeforeStormStayReadable runs one that is not UTC). And
// storm would spell the key text NOT NULL where the table says TEXT PRIMARY
// KEY, which is the same column. storm applies no DDL here, so neither is
// ever written to the database.
type Agent struct {
	ID        string
	VHost     *string
	Name      *string
	TokenHash *string
	Devices   *string
	Status    *string
	CreatedBy *string
	CreatedAt *time.Time
	UpdatedAt *time.Time
}

// Schema names the table and its key, which the struct cannot say.
func (a *Agent) Schema(t *storm.Table) {
	t.Name("agents")
	t.PrimaryKey(&a.ID)
	t.Col(&a.VHost).Named("vhost")
}
