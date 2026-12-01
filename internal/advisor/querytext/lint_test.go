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

import (
	"slices"
	"testing"

	"github.com/gsoultan/hermod/internal/advisor/queryplan"
)

func rules(fs []queryplan.Finding) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		out = append(out, f.Rule)
	}
	slices.Sort(out)
	return out
}

func TestLintFindsWhatTheTextCosts(t *testing.T) {
	for _, tc := range []struct {
		name, query string
		planned     bool
		want        []string
	}{
		{name: "every column", query: "SELECT * FROM orders WHERE id = {{.id}}", want: []string{RuleSelectStar}},
		{name: "every column of one table", query: "SELECT o.* FROM orders o WHERE o.id = $1", want: []string{RuleSelectStar}},
		{name: "an update of every row", query: "UPDATE stock SET qty = qty - {{.qty}}", want: []string{RuleWriteWithoutWhere}},
		{name: "a delete of every row", query: "DELETE FROM staging", want: []string{RuleWriteWithoutWhere}},
		{name: "not in a subquery", query: "SELECT id FROM orders o WHERE o.customer_id NOT IN (SELECT b.id FROM blocked b)", want: []string{RuleNotInSubquery}},
		{name: "a random order", query: "SELECT id FROM coupons ORDER BY random() LIMIT 1", want: []string{RuleOrderByRandom}},
		{name: "MySQL random", query: "SELECT id FROM coupons ORDER BY RAND() LIMIT 1", want: []string{RuleOrderByRandom}},
		{name: "a deep offset", query: "SELECT id FROM events ORDER BY id LIMIT 100 OFFSET 50000", want: []string{RuleOffsetPaging}},
		{name: "an offset from the message", query: "SELECT id FROM events ORDER BY id LIMIT 100 OFFSET {{.page_start}}", want: []string{RuleOffsetPaging}},
		{name: "a union that sorts", query: "SELECT id FROM a UNION SELECT id FROM b", want: []string{RuleUnionDistinct}},
		{name: "a leading wildcard, unplanned", query: "SELECT id FROM customers WHERE name LIKE '%son'", want: []string{RuleLeadingWildcard}},
		{name: "a wrapped column, unplanned", query: "SELECT id FROM customers WHERE LOWER(email) = {{.email}}", want: []string{RuleFunctionOnColumn}},
		{name: "a wrapped date, unplanned", query: "SELECT id FROM sales WHERE YEAR(created_at) = 2024 AND id > 0", want: []string{RuleFunctionOnColumn}},
		// The plan check reads these against the table's size and indexes,
		// which the text cannot: on PostgreSQL it is the plan that says.
		{name: "a leading wildcard, planned", query: "SELECT id FROM customers WHERE name LIKE '%son'", planned: true},
		{name: "a wrapped column, planned", query: "SELECT id FROM customers WHERE LOWER(email) = {{.email}}", planned: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := rules(Lint(tc.query, Options{Planned: tc.planned}))
			want := tc.want
			if want == nil {
				want = []string{}
			}
			if !slices.Equal(got, want) {
				t.Errorf("Lint(%q) = %v, want %v", tc.query, got, want)
			}
		})
	}
}

// A suggestion is shown only when there is one. Each of these is written
// well, or is something the rule must not mistake for the costly form.
func TestLintStaysQuietOnWellWrittenStatements(t *testing.T) {
	for _, q := range []string{
		"SELECT id, name FROM customers WHERE id = {{.id}}",
		"SELECT count(*) FROM orders WHERE customer_id = $1",
		"SELECT id FROM orders WHERE EXISTS (SELECT * FROM lines l WHERE l.order_id = orders.id)",
		"SELECT price * qty AS total FROM lines WHERE id = $1",
		"UPDATE stock SET qty = qty - {{.qty}} WHERE sku = {{.sku}}",
		"DELETE FROM staging WHERE batch = $1",
		"INSERT INTO audit (id, at) VALUES ({{.id}}, now())",
		"SELECT id FROM orders WHERE status NOT IN ('void', 'draft')",
		"SELECT id FROM events WHERE id > {{.last_id}} ORDER BY id LIMIT 100",
		"SELECT id FROM events ORDER BY id LIMIT 10 OFFSET 20",
		"SELECT id FROM a UNION ALL SELECT id FROM b",
		"SELECT id FROM customers WHERE name LIKE 'Ander%'",
		"SELECT LOWER(email) AS email FROM customers WHERE id = $1",
		"SELECT id FROM customers WHERE email = LOWER({{.email}})",
		"SELECT 'SELECT * FROM x' AS q, '%a' LIKE '%a' FROM t WHERE id = 1",
		"-- SELECT * FROM t\nSELECT id FROM t WHERE id = 1",
		"SELECT id FROM t WHERE note = '{{not a template}} ORDER BY random()'",
		"",
	} {
		if got := Lint(q, Options{}); len(got) != 0 {
			t.Errorf("Lint(%q) = %v, want nothing", q, rules(got))
		}
	}
}

// Every finding names what to do, not only what is wrong.
func TestLintFindingsSayWhatToDo(t *testing.T) {
	fs := Lint("UPDATE stock SET qty = 0", Options{})
	if len(fs) != 1 {
		t.Fatalf("got %d findings", len(fs))
	}
	f := fs[0]
	if f.Severity != queryplan.SeverityWarn || f.Title == "" || f.Detail == "" || f.Table != "stock" {
		t.Errorf("finding = %+v", f)
	}
}
