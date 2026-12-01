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

import "strings"

// site is a span of the statement's text, and what to put in its place.
type site struct {
	start, end int
	with       string
}

// subqueryStops are the words that make a subquery return something other
// than the rows of one table that its WHERE picks.
var subqueryStops = []string{"JOIN", "GROUP", "HAVING", "LIMIT", "OFFSET", "FETCH", "UNION", "INTERSECT", "EXCEPT", "ORDER", "WINDOW", "TOP"}

// RewriteNotIn rewrites each x NOT IN (SELECT y FROM t [WHERE c]) in query as
// NOT EXISTS (SELECT 1 FROM t WHERE t.y = x [AND (c)]). It works on the text
// as written, templates included, so the result is the statement to put back
// in the editor. False means nothing was rewritten.
//
// The two differ only on NULL: NOT IN returns no rows at all once the
// subquery returns a NULL, NOT EXISTS returns the rows that have no match.
// Everything else it rewrites only when it can tell the rows are the same:
// x must be a message value or a qualified column (a bare one could bind to
// the subquery's own table), y a column, and the subquery one table with at
// most a WHERE.
func RewriteNotIn(query string) (string, bool) {
	toks := tokenize(query)
	var sites []site
	for i := range toks {
		if s, ok := notInSite(query, toks, i); ok {
			sites = append(sites, s)
		}
	}
	if len(sites) == 0 {
		return query, false
	}
	var b strings.Builder
	last := 0
	for _, s := range sites {
		if s.start < last {
			continue
		}
		b.WriteString(query[last:s.start])
		b.WriteString(s.with)
		last = s.end
	}
	b.WriteString(query[last:])
	return b.String(), true
}

// notInSite reads x NOT IN (SELECT ...) with NOT at i.
func notInSite(s string, toks []token, i int) (site, bool) {
	if !toks[i].is("NOT") || !at(toks, i+1).is("IN") || !at(toks, i+2).isPunct("(") || !at(toks, i+3).is("SELECT") {
		return site{}, false
	}
	xStart, ok := operandBefore(toks, i)
	if !ok {
		return site{}, false
	}
	open := i + 2
	shut := closing(toks, open)
	if shut >= len(toks) {
		return site{}, false
	}
	sub, ok := readSubquery(s, toks, open+2, shut)
	if !ok {
		return site{}, false
	}
	x := s[toks[xStart].start:toks[i-1].end]
	with := "NOT EXISTS (SELECT 1 FROM " + sub.from + " WHERE " + sub.column + " = " + x
	if sub.where != "" {
		with += " AND (" + sub.where + ")"
	}
	with += ")"
	return site{start: toks[xStart].start, end: toks[shut].end, with: with}, true
}

// operandBefore finds the start of the value NOT IN at i tests: a message
// value or parameter, or a qualified column, standing alone in its condition.
func operandBefore(toks []token, i int) (int, bool) {
	start := i - 1
	switch at(toks, start).kind {
	case tmpl, param:
	case word, ident:
		for at(toks, start-1).isPunct(".") && at(toks, start-2).names() {
			start -= 2
		}
		if start == i-1 {
			return 0, false
		}
	default:
		return 0, false
	}
	p := at(toks, start-1)
	if !p.isAny("WHERE", "AND", "OR", "ON", "HAVING") && !p.isPunct("(") {
		return 0, false
	}
	return start, true
}

// subquery is a one-table subquery as NOT EXISTS needs it.
type subquery struct {
	// column is the subquery's column, qualified with its table or alias.
	column string
	// from is the table as written, with its alias.
	from string
	// where is the subquery's own condition, or "".
	where string
}

// readSubquery reads SELECT [DISTINCT] y FROM t [[AS] a] [WHERE c] between
// from (the token after SELECT) and shut.
func readSubquery(s string, toks []token, from, shut int) (subquery, bool) {
	for j := from; j < shut; j++ {
		if toks[j].depth == toks[from].depth && (toks[j].isAny(subqueryStops...) || toks[j].isPunct(",")) {
			return subquery{}, false
		}
	}
	i := from
	if at(toks, i).isAny("DISTINCT", "ALL") {
		i++
	}
	colEnd, qualified := columnRef(toks, i)
	if colEnd == i || !at(toks, colEnd).is("FROM") {
		return subquery{}, false
	}
	column := joinText(toks[i:colEnd])
	tStart := colEnd + 1
	tEnd, _ := columnRef(toks, tStart)
	if tEnd == tStart {
		return subquery{}, false
	}
	name := joinText(toks[tStart:tEnd])
	fromEnd := tEnd
	if at(toks, fromEnd).is("AS") {
		fromEnd++
	}
	if a := at(toks, fromEnd); a.names() && !a.is("WHERE") && fromEnd < shut {
		name = a.text
		fromEnd++
	}
	if fromEnd < shut && !toks[fromEnd].is("WHERE") {
		return subquery{}, false
	}
	sub := subquery{column: column, from: s[toks[tStart].start:toks[fromEnd-1].end]}
	if !qualified {
		sub.column = name + "." + column
	}
	if fromEnd < shut {
		// WHERE with nothing after it yet: a statement still being written.
		if fromEnd+1 >= shut {
			return subquery{}, false
		}
		sub.where = strings.TrimSpace(s[toks[fromEnd+1].start:toks[shut-1].end])
		if sub.where == "" {
			return subquery{}, false
		}
	}
	return sub, true
}
