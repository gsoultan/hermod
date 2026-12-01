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
	"strings"

	"github.com/gsoultan/hermod/internal/advisor/queryplan"
)

// wrappingFunctions are the functions that, around a column in a condition,
// stop an ordinary index on that column from serving it. The value is the
// advice for that kind of function.
var wrappingFunctions = map[string]string{
	"LOWER": caseAdvice, "UPPER": caseAdvice,
	"TRIM": trimAdvice, "LTRIM": trimAdvice, "RTRIM": trimAdvice,
	"DATE": dateAdvice, "YEAR": dateAdvice, "MONTH": dateAdvice, "DAY": dateAdvice,
	"DATE_TRUNC": dateAdvice, "DATE_FORMAT": dateAdvice, "TO_CHAR": dateAdvice, "TO_DATE": dateAdvice,
	"CAST": castAdvice, "CONVERT": castAdvice,
	"COALESCE": nullAdvice, "IFNULL": nullAdvice, "ISNULL": nullAdvice, "NVL": nullAdvice,
	"SUBSTRING": substrAdvice, "SUBSTR": substrAdvice, "LEFT": substrAdvice,
}

const (
	caseAdvice = "Store the value in one case and compare it as stored, or create an index on the expression itself " +
		"(PostgreSQL and MySQL 8 index expressions; SQL Server indexes a computed column)."
	trimAdvice = "Trim the value when it is written, so the column can be compared as it is, " +
		"or create an index on the trimmed expression."
	dateAdvice = "Compare the column to a range instead, which an index on it serves: for a year, " +
		"created_at >= '2024-01-01' AND created_at < '2025-01-01'; for a day, created_at >= {{.day}} AND created_at < the day after."
	castAdvice   = "Convert the value you compare it with instead of the column, so the column is compared as it is stored."
	nullAdvice   = "Spell the NULL case out instead: COALESCE(col, 0) = 5 is col = 5 for any value other than the default."
	substrAdvice = "For a prefix, col LIKE 'abc%' can use an index on the column; otherwise create an index on the expression."
)

// conditionStarts are the tokens a condition follows.
var conditionStarts = []string{"WHERE", "AND", "OR", "ON", "NOT", "HAVING", "WHEN"}

// comparisons are what make a wrapped column a condition rather than a
// value the statement returns.
var comparisons = []string{"=", "<", ">", "<=", ">=", "<>", "!="}

// notColumns are words that read like a column name in an argument and are not.
var notColumns = []string{"CURRENT_DATE", "CURRENT_TIMESTAMP", "CURRENT_TIME", "LOCALTIME", "LOCALTIMESTAMP", "NULL", "TRUE", "FALSE"}

// functionOnColumn finds fn(column) compared in a condition, where fn is one
// of wrappingFunctions and column is the function's only column argument.
func functionOnColumn(s string, toks []token, i int) (queryplan.Finding, bool) {
	t := toks[i]
	advice, ok := wrappingFunctions[strings.ToUpper(t.text)]
	if t.kind != word || !ok || !at(toks, i+1).isPunct("(") {
		return queryplan.Finding{}, false
	}
	prev := at(toks, i-1)
	if !prev.isAny(conditionStarts...) && !prev.isPunct("(") {
		return queryplan.Finding{}, false
	}
	shut := closing(toks, i+1)
	after := at(toks, shut+1)
	if !isComparison(after) {
		return queryplan.Finding{}, false
	}
	col, ok := onlyColumn(toks, i+2, shut)
	if !ok {
		return queryplan.Finding{}, false
	}
	fn := strings.ToUpper(t.text)
	return queryplan.Finding{
		Rule: RuleFunctionOnColumn, Severity: queryplan.SeverityInfo,
		Title: fn + "() around " + col + " stops an index on it from being used",
		Detail: "The database has to work out " + s[t.start:toks[shut].end] + " for every row before it can compare it, " +
			"so an index on " + col + " cannot narrow the search, and on a large table every row is read. " + advice,
	}, true
}

func isComparison(t token) bool {
	if t.kind == punct {
		for _, c := range comparisons {
			if t.text == c {
				return true
			}
		}
		return false
	}
	return t.isAny("LIKE", "ILIKE", "IN", "BETWEEN")
}

// onlyColumn reads the arguments between from and shut, and returns the one
// column they name when every other argument is a literal or a type.
func onlyColumn(toks []token, from, shut int) (string, bool) {
	col := ""
	for i := from; i < shut; {
		t := toks[i]
		switch {
		case t.kind == str || t.kind == number || t.isPunct(","):
			i++
		case t.is("AS"):
			// CAST(col AS type): the rest is the type.
			return col, col != ""
		case t.names() && !t.isAny(notColumns...):
			end, _ := columnRef(toks, i)
			if at(toks, end).isPunct("(") || col != "" {
				return "", false
			}
			col = joinText(toks[i:end])
			i = end
		default:
			return "", false
		}
	}
	return col, col != ""
}

// joinText is the tokens' text with no spaces: a qualified name as one word.
func joinText(toks []token) string {
	var b strings.Builder
	for _, t := range toks {
		b.WriteString(t.text)
	}
	return b.String()
}
