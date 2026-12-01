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
	"strconv"
	"strings"

	"github.com/gsoultan/hermod/internal/advisor/queryplan"
)

// Rules a finding from the text can come from. Leading wildcard shares its
// name with the plan check's rule: it is the same advice, read from the text
// where no plan is available.
const (
	RuleSelectStar        = "select_star"
	RuleWriteWithoutWhere = "write_without_where"
	RuleNotInSubquery     = "not_in_subquery"
	RuleOrderByRandom     = "order_by_random"
	RuleOffsetPaging      = "offset_paging"
	RuleUnionDistinct     = "union_distinct"
	RuleLeadingWildcard   = queryplan.RuleLeadingWildcard
	RuleFunctionOnColumn  = "function_on_column"
)

// DeepOffset is the OFFSET from which skipping rows costs more than reading
// the page: the database reads every skipped row to throw it away.
const DeepOffset = 1000

// Options says what else is reading the statement.
type Options struct {
	// Planned is true when the statement's plan is checked as well. The plan
	// knows each table's size and indexes, so whether a condition defeats an
	// index is left to it, and the text says nothing about that.
	Planned bool
}

// rule reads the tokens at i and returns a finding, or false.
type rule func(s string, toks []token, i int) (queryplan.Finding, bool)

// Lint reads query as written and returns what in its text makes the database
// do work it need not, each with what to do instead. It returns nothing for a
// statement written well: a suggestion is made only when there is one.
func Lint(query string, opts Options) []queryplan.Finding {
	toks := tokenize(query)
	if len(toks) == 0 {
		return nil
	}
	rules := []rule{selectStar, notInSubquery, orderByRandom, offsetPaging, unionDistinct}
	if !opts.Planned {
		rules = append(rules, leadingWildcard, functionOnColumn)
	}
	var out []queryplan.Finding
	if f, ok := writeWithoutWhere(toks); ok {
		out = append(out, f)
	}
	for i := range toks {
		for _, r := range rules {
			if f, ok := r(query, toks, i); ok {
				out = append(out, f)
			}
		}
	}
	return dedupe(out)
}

// dedupe keeps one finding per rule and subject: three SELECT * in one
// statement are one piece of advice.
func dedupe(fs []queryplan.Finding) []queryplan.Finding {
	seen := map[string]bool{}
	out := fs[:0]
	for _, f := range fs {
		key := f.Rule + "\x00" + f.Title
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, f)
	}
	return out
}

// selectStar finds * in the outermost select list, alone or as table.*.
// count(*), a * b and EXISTS (SELECT * ...) are not it.
func selectStar(_ string, toks []token, i int) (queryplan.Finding, bool) {
	t := toks[i]
	if !t.isPunct("*") || t.depth != 0 {
		return queryplan.Finding{}, false
	}
	prev := i - 1
	if at(toks, prev).isPunct(".") {
		prev -= 2
		for at(toks, prev).isPunct(".") {
			prev -= 2
		}
	}
	p := at(toks, prev)
	if !p.isAny("SELECT", "DISTINCT", "ALL") && !p.isPunct(",") {
		return queryplan.Finding{}, false
	}
	return queryplan.Finding{
		Rule: RuleSelectStar, Severity: queryplan.SeverityInfo,
		Title: "Reads every column",
		Detail: "SELECT * sends every column of every matching row, including wide text and JSON the flow may never use, " +
			"and stops the database from answering from an index alone. Name only the columns the flow needs; " +
			"it also keeps the step working when someone adds a column to the table.",
	}, true
}

// writeWithoutWhere finds an UPDATE or DELETE with no WHERE: it changes every
// row of the table, once for each message.
func writeWithoutWhere(toks []token) (queryplan.Finding, bool) {
	first := toks[0]
	if !first.isAny("UPDATE", "DELETE") {
		return queryplan.Finding{}, false
	}
	for _, t := range toks {
		if t.depth == 0 && t.isAny("WHERE", "LIMIT") {
			return queryplan.Finding{}, false
		}
	}
	i := 1
	if first.is("DELETE") && at(toks, i).is("FROM") {
		i++
	}
	if at(toks, i).is("ONLY") {
		i++
	}
	table := ""
	if end, _ := columnRef(toks, i); end > i {
		table = joinText(toks[i:end])
	}
	verb, did := "Changes", "changes"
	if first.is("DELETE") {
		verb, did = "Deletes", "deletes"
	}
	title := verb + " every row"
	if table != "" {
		title += " of " + table
	}
	return queryplan.Finding{
		Rule: RuleWriteWithoutWhere, Severity: queryplan.SeverityWarn, Table: table,
		Title: title,
		Detail: "There is no WHERE, so the statement " + did + " the whole table each time it runs, which is once for every message, " +
			"and holds a lock on every row while it does. Add a WHERE that picks the rows this message is about, " +
			"for example WHERE id = {{.id}}.",
	}, true
}

// notInSubquery finds NOT IN (SELECT ...).
func notInSubquery(s string, toks []token, i int) (queryplan.Finding, bool) {
	if !toks[i].is("NOT") || !at(toks, i+1).is("IN") || !at(toks, i+2).isPunct("(") || !at(toks, i+3).is("SELECT") {
		return queryplan.Finding{}, false
	}
	f := queryplan.Finding{
		Rule: RuleNotInSubquery, Severity: queryplan.SeverityWarn,
		Title: "NOT IN (SELECT …) is slow and drops every row on a NULL",
		Detail: "The database cannot turn NOT IN over a subquery into an anti-join that uses an index, and once the subquery " +
			"returns a single NULL the condition is never true, so no rows come back at all. NOT EXISTS (SELECT 1 FROM … WHERE … = …) " +
			"is read through an index on the subquery's column and returns the rows most people expect.",
	}
	if site, ok := notInSite(s, toks, i); ok {
		f.Rewrite = site.with
	}
	return f, true
}

// randomFunctions sort every row into a random order, one engine each.
var randomFunctions = []string{"RANDOM", "RAND", "NEWID"}

// orderByRandom finds ORDER BY random() and its MySQL and SQL Server forms.
func orderByRandom(_ string, toks []token, i int) (queryplan.Finding, bool) {
	if !toks[i].is("ORDER") || !at(toks, i+1).is("BY") || !at(toks, i+2).isAny(randomFunctions...) || !at(toks, i+3).isPunct("(") {
		return queryplan.Finding{}, false
	}
	return queryplan.Finding{
		Rule: RuleOrderByRandom, Severity: queryplan.SeverityWarn,
		Title: "Sorts every row to pick a random one",
		Detail: "ORDER BY " + strings.ToLower(toks[i+2].text) + "() gives each matching row a random number and sorts all of them, " +
			"however few the LIMIT keeps, so it slows down as the table grows. Narrow the rows with a WHERE first, or pick by key: " +
			"WHERE id >= (a random id) ORDER BY id LIMIT 1.",
	}, true
}

// offsetPaging finds an OFFSET deep enough to matter, or one taken from the
// message, which grows with every page.
func offsetPaging(_ string, toks []token, i int) (queryplan.Finding, bool) {
	if !toks[i].is("OFFSET") {
		return queryplan.Finding{}, false
	}
	n := at(toks, i+1)
	switch n.kind {
	case number:
		v, err := strconv.ParseFloat(n.text, 64)
		if err != nil || v < DeepOffset {
			return queryplan.Finding{}, false
		}
	case tmpl, param:
	default:
		return queryplan.Finding{}, false
	}
	return queryplan.Finding{
		Rule: RuleOffsetPaging, Severity: queryplan.SeverityInfo,
		Title: "OFFSET reads every row it skips",
		Detail: "To skip rows the database still reads them and throws them away, so each page costs more than the one before. " +
			"Page by key instead: remember the last id a page returned and ask for WHERE id > {{.last_id}} ORDER BY id LIMIT 100, " +
			"which an index on id answers directly.",
	}, true
}

// unionDistinct finds UNION without ALL.
func unionDistinct(_ string, toks []token, i int) (queryplan.Finding, bool) {
	if !toks[i].is("UNION") || at(toks, i+1).isAny("ALL", "DISTINCT") {
		return queryplan.Finding{}, false
	}
	return queryplan.Finding{
		Rule: RuleUnionDistinct, Severity: queryplan.SeverityInfo,
		Title: "UNION removes duplicates, which costs a sort",
		Detail: "UNION compares every row of both parts to drop duplicates. If the parts cannot return the same row, or duplicates " +
			"do not matter to the flow, UNION ALL returns the same rows without that work.",
	}, true
}

// leadingWildcard finds column LIKE '%...': no ordinary index can serve a
// pattern that does not fix its first characters.
func leadingWildcard(_ string, toks []token, i int) (queryplan.Finding, bool) {
	if !toks[i].isAny("LIKE", "ILIKE") {
		return queryplan.Finding{}, false
	}
	lhs := i - 1
	if at(toks, lhs).is("NOT") {
		lhs--
	}
	if !at(toks, lhs).names() || at(toks, lhs).isAny("WHERE", "AND", "OR") {
		return queryplan.Finding{}, false
	}
	pat := at(toks, i+1)
	if pat.is("CONCAT") && at(toks, i+2).isPunct("(") {
		pat = at(toks, i+3)
	}
	if pat.kind != str || !strings.HasPrefix(pat.text, "'%") {
		return queryplan.Finding{}, false
	}
	col := toks[lhs].text
	return queryplan.Finding{
		Rule: RuleLeadingWildcard, Severity: queryplan.SeverityInfo,
		Title: "A pattern that starts with % reads every row",
		Detail: "An ordinary index on " + col + " is sorted by its first characters, and " + pat.text + " does not fix them, so on a large table " +
			"every row is read. Match from the start ('abc%') if that is what is meant; otherwise use a full-text or trigram index " +
			"(PostgreSQL pg_trgm, MySQL FULLTEXT, SQL Server full-text search).",
	}, true
}
