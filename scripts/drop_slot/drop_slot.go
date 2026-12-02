// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package main

import (
	"database/sql"
	"log"

	_ "github.com/gsoultan/hermod/pkg/infra/pgdriver"
)

func main() {
	db, err := sql.Open("pgx", "postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	_, err = db.Exec("SELECT pg_drop_replication_slot('cdc_slot_2')")
	if err != nil {
		log.Printf("Failed to drop slot (maybe already gone): %v", err)
	} else {
		log.Println("Successfully dropped cdc_slot_2 from postgres database")
	}
}
