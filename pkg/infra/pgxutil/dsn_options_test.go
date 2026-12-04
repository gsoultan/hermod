// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package pgxutil

import (
	"errors"
	"testing"

	"github.com/gsoultan/caduceus/wire"
)

// An operator behind an older PgBouncer in transaction mode turns prepared
// statements off the way pgx taught them to, in the DSN:
// statement_cache_capacity=0 or default_query_exec_mode=exec. caduceus up to
// v0.2.2 dropped both keys, and Hermod built its options from the pooler
// markers alone, so a pooler that neither a marker nor the port probe found
// still got named statements and failed with "prepared statement ... does not
// exist". caduceus v0.2.3 reads the keys (caduceus.ParseOptions); Hermod's own
// paths, which pass options in code, must read them too.
func TestDSNOptions(t *testing.T) {
	for _, tc := range []struct {
		name, dsn string
		pooled    bool
		wantStmt  int
	}{
		{"plain", "postgres://u@db/app?sslmode=disable", false, 0},
		{"declared pooler", "postgres://u@db/app?pgbouncer=true", true, -1},
		{"cache capacity zero", "postgres://u@db/app?statement_cache_capacity=0", false, -1},
		{"exec mode", "postgres://u@db/app?default_query_exec_mode=exec", false, -1},
		{"keywords", "host=db dbname=app default_query_exec_mode=simple_protocol", false, -1},
		{"explicit capacity", "postgres://u@db/app?statement_cache_capacity=64", false, 64},
		{"pooler wins over a capacity", "postgres://u@db/app?statement_cache_capacity=64", true, -1},
		{"with Hermod keys", "postgres://u@db/app?pool_lookup_reserve=2&statement_cache_capacity=0", false, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DSNOptions(tc.dsn, tc.pooled)
			if err != nil {
				t.Fatalf("DSNOptions: %v", err)
			}
			if got.StatementCacheCapacity != tc.wantStmt {
				t.Errorf("StatementCacheCapacity = %d, want %d", got.StatementCacheCapacity, tc.wantStmt)
			}
		})
	}
}

// A mode pgx never knew is a typo, and is refused rather than read as the
// default: the operator who wrote it meant to turn something off.
func TestDSNOptionsRefusesAnUnknownExecMode(t *testing.T) {
	_, err := DSNOptions("postgres://u@db/app?default_query_exec_mode=exce", false)
	if !errors.Is(err, wire.ErrInvalidConnString) {
		t.Fatalf("err = %v, want wire.ErrInvalidConnString", err)
	}
}
