// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package querytext

import "testing"

func TestRewriteNotIn(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{
			name: "a qualified column against an aliased table",
			in:   "SELECT o.id FROM orders o WHERE o.customer_id NOT IN (SELECT b.id FROM blocked b) ORDER BY o.id",
			want: "SELECT o.id FROM orders o WHERE NOT EXISTS (SELECT 1 FROM blocked b WHERE b.id = o.customer_id) ORDER BY o.id",
		},
		{
			name: "the subquery's own filter is kept",
			in:   "SELECT o.id FROM orders o WHERE o.status = 'open' AND o.customer_id NOT IN (SELECT customer_id FROM blocked WHERE until > now())",
			want: "SELECT o.id FROM orders o WHERE o.status = 'open' AND NOT EXISTS (SELECT 1 FROM blocked WHERE blocked.customer_id = o.customer_id AND (until > now()))",
		},
		{
			name: "a message value",
			in:   "SELECT 1 FROM dual_check WHERE {{.after.sku}} NOT IN (SELECT sku FROM discontinued d)",
			want: "SELECT 1 FROM dual_check WHERE NOT EXISTS (SELECT 1 FROM discontinued d WHERE d.sku = {{.after.sku}})",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := RewriteNotIn(tc.in)
			if !ok || got != tc.want {
				t.Errorf("got %q, %v\nwant %q", got, ok, tc.want)
			}
		})
	}
}

// What cannot be rewritten without changing which rows come back is left
// as written.
func TestRewriteNotInLeavesWhatItCannotProve(t *testing.T) {
	for _, in := range []string{
		// customer_id unqualified would bind to the subquery's own column.
		"SELECT id FROM orders WHERE customer_id NOT IN (SELECT customer_id FROM blocked)",
		// Two tables in the subquery: which one id belongs to is unknown.
		"SELECT 1 FROM o WHERE o.c NOT IN (SELECT id FROM a, b)",
		"SELECT 1 FROM o WHERE o.c NOT IN (SELECT id FROM a JOIN b ON a.x = b.x)",
		// Grouping and limits change what the subquery returns.
		"SELECT 1 FROM o WHERE o.c NOT IN (SELECT id FROM a GROUP BY id)",
		"SELECT 1 FROM o WHERE o.c NOT IN (SELECT id FROM a LIMIT 5)",
		"SELECT 1 FROM o WHERE o.c NOT IN (SELECT id FROM a UNION SELECT id FROM b)",
		// An expression, not a column.
		"SELECT 1 FROM o WHERE o.c NOT IN (SELECT id + 1 FROM a)",
		// A list, not a subquery.
		"SELECT 1 FROM o WHERE o.c NOT IN (1, 2)",
	} {
		if got, ok := RewriteNotIn(in); ok {
			t.Errorf("RewriteNotIn(%q) = %q, want it left alone", in, got)
		}
	}
}

// Half-written statements are what the editor holds most of the time; none
// of them may panic the check.
func TestHalfWrittenStatementsDoNotPanic(t *testing.T) {
	full := "SELECT o.id FROM orders o WHERE o.c NOT IN (SELECT b.id FROM blocked b WHERE b.x = LOWER(o.y)) AND YEAR(o.at) = 2024 ORDER BY random() OFFSET {{.n}}"
	for n := range len(full) + 1 {
		q := full[:n]
		Lint(q, Options{})
		RewriteNotIn(q)
		RewriteNotIn(q + ")")
	}
}

func FuzzLint(f *testing.F) {
	f.Add("SELECT * FROM t WHERE a.b NOT IN (SELECT x FROM y WHERE)")
	f.Add("UPDATE t SET a = 1")
	f.Fuzz(func(t *testing.T, q string) {
		Lint(q, Options{})
		RewriteNotIn(q)
	})
}
