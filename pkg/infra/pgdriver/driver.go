// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package pgdriver registers caduceus's database/sql driver under the names
// Hermod opens PostgreSQL by: "pgx", which every driver-keyed rule in Hermod
// uses (sqlutil.CanonicalDriver, the storage queries, the advisor), and
// "postgres". Import it for its side effect wherever sql.Open("pgx", ...) or
// sql.Open("postgres", ...) is called.
//
// The names outlive the driver they came from. Renaming "pgx" would touch
// every rule keyed on it and every stored workflow that names it, for no
// change in behaviour.
package pgdriver

import (
	"database/sql"
	"slices"

	"github.com/gsoultan/caduceus/stdlib"
)

// Names are the database/sql driver names this package registers.
var Names = []string{"pgx", "postgres"}

func init() {
	registered := sql.Drivers()
	for _, name := range Names {
		if !slices.Contains(registered, name) {
			sql.Register(name, stdlib.Driver{})
		}
	}
}
