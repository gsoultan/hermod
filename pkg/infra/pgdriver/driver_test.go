// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package pgdriver

import (
	"database/sql"
	"slices"
	"testing"

	"github.com/gsoultan/caduceus/stdlib"
)

// Every name Hermod opens PostgreSQL by must reach caduceus's driver, and
// opening one must not need pgx.
func TestRegistersCaduceusUnderHermodsNames(t *testing.T) {
	for _, name := range Names {
		if !slices.Contains(sql.Drivers(), name) {
			t.Fatalf("%q is not registered", name)
		}
		db, err := sql.Open(name, "postgres://u@127.0.0.1:1/db?sslmode=disable")
		if err != nil {
			t.Fatalf("sql.Open(%q): %v", name, err)
		}
		if _, ok := db.Driver().(stdlib.Driver); !ok {
			t.Errorf("%q opens %T, want caduceus's stdlib.Driver", name, db.Driver())
		}
		_ = db.Close()
	}
}
