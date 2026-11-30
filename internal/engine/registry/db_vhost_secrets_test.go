// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package registry

import (
	"path/filepath"
	"testing"
)

// The SQL builder in the Execute SQL, DB Lookup and Batch SQL forms runs its
// query through GetDB with a connection whose host, user and password are
// {{secret.NAME}} references saved in the connection's vhost. GetDB used to
// take no vhost, so those references were looked up as global secrets only and
// the query failed with "unresolved reference(s): secret ..." while Test
// Connection on the same connection, which sends its vhost, passed.
//
// The two vhosts here hold the same name for different databases, and the
// config text is identical: a pool keyed on the config alone would hand the
// second vhost the first vhost's connection.
func TestGetDBResolvesSecretsInTheConnectionsVHost(t *testing.T) {
	dir := t.TempDir()
	alphaPath := filepath.Join(dir, "alpha.db")
	betaPath := filepath.Join(dir, "beta.db")
	seedSQLite(t, alphaPath, "alpha_only")
	seedSQLite(t, betaPath, "beta_only")

	reg, st := newSecretRegistry(t)
	st.set("tenant-a", "DB_PATH", alphaPath)
	st.set("tenant-b", "DB_PATH", betaPath)
	config := map[string]string{"path": "{{secret.DB_PATH}}"}

	tests := []struct {
		vhost string
		table string
	}{
		{"tenant-a", "alpha_only"},
		{"tenant-b", "beta_only"},
	}
	for _, tc := range tests {
		t.Run(tc.vhost, func(t *testing.T) {
			db, err := reg.GetDB(t.Context(), "sqlite", tc.vhost, config)
			if err != nil {
				t.Fatalf("GetDB in %s: %v", tc.vhost, err)
			}
			if _, err := db.ExecContext(t.Context(), "SELECT 1 FROM "+tc.table); err != nil {
				t.Fatalf("%s was not connected to its own database: %v", tc.vhost, err)
			}
		})
	}
}

// A connection with no vhost reads no vhost's secret: the reference stays
// unresolved and says so, rather than borrowing some vhost's value.
func TestGetDBWithNoVHostReadsNoVHostsSecret(t *testing.T) {
	reg, st := newSecretRegistry(t)
	st.set("tenant-a", "DB_PATH", filepath.Join(t.TempDir(), "a.db"))
	_, err := reg.GetDB(t.Context(), "sqlite", "", map[string]string{"path": "{{secret.DB_PATH}}"})
	if err == nil {
		t.Fatal("GetDB with no vhost resolved a vhost's secret")
	}
}
