// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package lookup

import (
	"context"
	"strings"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// failedLookup runs cfg with onMiss=fail and returns the error's text.
func failedLookup(t *testing.T, cfg, fields map[string]any) string {
	t.Helper()
	tr, reg := newFlattenFixture(t)
	if _, err := reg.db.ExecContext(t.Context(),
		`INSERT INTO users(id, email, name) VALUES ('blank',NULL,'No Email')`); err != nil {
		t.Fatalf("insert: %v", err)
	}
	cfg["onMiss"] = "fail"

	msg := message.AcquireMessage()
	t.Cleanup(msg.Release)
	for k, v := range fields {
		msg.SetData(k, v)
	}
	_, err := tr.Transform(context.WithValue(t.Context(), hermod.RegistryKey, reg), msg, cfg)
	if err == nil {
		t.Fatal("onMiss=fail produced no error")
	}
	return err.Error()
}

// A lookup that runs a query, or a WHERE clause, has no key field, and a query
// has no table either. Its miss used to be reported from those two anyway:
//
//	db_lookup: no value for key path "" against table "" (the path resolved to nothing on this message)
//
// which names nothing the operator configured and blames a path that does not
// exist, when what happened is that the query ran and returned no row.
func TestMissErrorDescribesWhatTheLookupRan(t *testing.T) {
	query := func(q, column string) map[string]any {
		cfg := queryModeConfig(q)
		cfg["valueColumn"] = column
		return cfg
	}
	table := func(keyField string) map[string]any {
		return map[string]any{"sourceId": "src1", "mode": "table", "table": "users",
			"keyColumn": "id", "keyField": keyField, "valueColumn": "email", "targetField": "found"}
	}
	byID := "SELECT email, name FROM users WHERE id = {{.user_id}}"

	cases := []struct {
		name   string
		cfg    map[string]any
		fields map[string]any
		want   []string
		not    []string
	}{
		{"query, no matching row", query(byID, "email"), map[string]any{"user_id": "nobody"},
			[]string{"the query returned no row", "were filled in"}, []string{"nobody"}},
		{"query, a token is missing", query(byID, "email"), map[string]any{"other": 1},
			[]string{"the query returned no row", "{{user_id}}", "empty on this message"}, nil},
		{"query, a token is an empty string", query(byID, "email"), map[string]any{"user_id": ""},
			[]string{"{{user_id}}", "empty on this message"}, nil},
		{"query, source. prefix is not reported empty", query("SELECT email FROM users WHERE id = {{source.user_id}}", "email"),
			map[string]any{"user_id": "nobody"}, []string{"were filled in"}, []string{"empty on this message"}},
		{"query without tokens", query("SELECT email FROM users WHERE id = 'nobody'", "email"), nil,
			[]string{"the query returned no row"}, []string{"filled in", "empty on this message"}},
		{"query, the column is NULL", query(byID, "email"), map[string]any{"user_id": "blank"},
			[]string{"found a row", `"email"`, "NULL"}, []string{"returned no row"}},
		{"query, the column is not selected", query(byID, "phone"), map[string]any{"user_id": "u1"},
			[]string{"found a row", `no "phone" column`}, []string{"returned no row"}},
		{"where clause, no matching row", whereConfig("id = {{.user_id}}"), map[string]any{"user_id": "nobody"},
			[]string{`table "users"`, "Where Clause", "were filled in"}, nil},
		{"where clause, a token is missing", whereConfig("id = {{.after.user_id}}"), map[string]any{"other": 1},
			[]string{`table "users"`, "{{.after.user_id}}", "empty on this message"}, nil},
		{"table, no matching row", table("user_id"), map[string]any{"user_id": "nobody"},
			[]string{`no row in table "users"`, `"user_id" = nobody`}, nil},
		{"table, the column is NULL", table("user_id"), map[string]any{"user_id": "blank"},
			[]string{"found a row", `"email"`, "NULL"}, []string{"no row in table"}},
		{"table, the key is missing", table("user_id"), map[string]any{"other": 1},
			[]string{`key path "user_id"`, `table "users"`}, nil},
		{"nothing to look up by", table(""), map[string]any{"user_id": "u1"},
			[]string{"nothing to look up by"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := failedLookup(t, tc.cfg, tc.fields)
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("error %q does not say %q", got, w)
				}
			}
			for _, n := range append(tc.not, `key path ""`, `table ""`) {
				if strings.Contains(got, n) {
					t.Errorf("error %q says %q", got, n)
				}
			}
		})
	}
}

// A NULL column is still a miss under every policy; only the words changed.
func TestANullColumnStillFollowsTheMissPolicy(t *testing.T) {
	tr, reg := newFlattenFixture(t)
	if _, err := reg.db.ExecContext(t.Context(), `INSERT INTO users(id, email, name) VALUES ('blank',NULL,'x')`); err != nil {
		t.Fatalf("insert: %v", err)
	}
	cfg := queryModeConfig("SELECT email FROM users WHERE id = {{.user_id}}")
	cfg["valueColumn"] = "email"
	cfg["targetField"] = "found"

	if got := runCDCLookup(t, tr, reg, cfg, map[string]any{"user_id": "blank"}); got["found"] != nil {
		t.Errorf("passthrough wrote %#v", got["found"])
	}
	cfg["defaultValue"] = "none"
	if got := runCDCLookup(t, tr, reg, cfg, map[string]any{"user_id": "blank"}); got["found"] != "none" {
		t.Errorf("found = %#v, want the default value", got["found"])
	}
}
