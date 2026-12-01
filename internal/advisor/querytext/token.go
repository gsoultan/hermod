// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package querytext reads a SQL statement as written, before any database is
// asked about it, for what in its text makes the database do work it need not:
// every column read, every row changed, an index a condition cannot use. It
// works on every engine, which the plan check (package queryplan) cannot, and
// on PostgreSQL it leaves the questions a plan answers better to the plan.
package querytext

import "strings"

// kind is what a token is.
type kind int

const (
	word   kind = iota // a keyword or an unquoted identifier
	ident              // a "quoted identifier" or `backquoted` one
	number             // 42, 3.5
	str                // 'a string literal'
	tmpl               // {{.path}}: a message value, bound as a parameter
	param              // $1 or ?
	punct              // an operator or punctuation
)

// token is one piece of a statement, where it starts and ends in the text,
// and how many parentheses enclose it.
type token struct {
	kind       kind
	text       string
	start, end int
	depth      int
}

// is reports whether t is the keyword w, in any case.
func (t token) is(w string) bool { return t.kind == word && strings.EqualFold(t.text, w) }

// isAny reports whether t is one of the keywords ws.
func (t token) isAny(ws ...string) bool {
	for _, w := range ws {
		if t.is(w) {
			return true
		}
	}
	return false
}

// isPunct reports whether t is the punctuation p.
func (t token) isPunct(p string) bool { return t.kind == punct && t.text == p }

// names reports whether t can be part of a column or table name.
func (t token) names() bool { return t.kind == word || t.kind == ident }

// operators are the punctuation read as one token, longest first.
var operators = []string{"<=", ">=", "<>", "!=", "::", "||"}

// tokenize splits s into tokens. Comments are dropped; literals, quoted
// identifiers and templates are single tokens, so nothing inside them is
// mistaken for a keyword.
func tokenize(s string) []token {
	var out []token
	depth := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' {
			i++
			continue
		}
		if j := skipComment(s, i); j > i {
			i = j
			continue
		}
		t := next(s, i)
		switch {
		case t.isPunct("("):
			t.depth = depth
			depth++
		case t.isPunct(")"):
			depth = max(depth-1, 0)
			t.depth = depth
		default:
			t.depth = depth
		}
		out = append(out, t)
		i = t.end
	}
	return out
}

// next reads the token that starts at i.
func next(s string, i int) token {
	c := s[i]
	k, end := punct, i+1
	switch {
	case c == '\'':
		k, end = str, closeQuote(s, i, '\'')
	case c == '"' || c == '`':
		k, end = ident, closeQuote(s, i, c)
	case strings.HasPrefix(s[i:], "{{"):
		k, end = tmpl, len(s)
		if n := strings.Index(s[i+2:], "}}"); n >= 0 {
			end = i + 2 + n + 2
		}
	case c == '$' && i+1 < len(s) && isDigit(s[i+1]):
		k, end = param, scan(s, i+1, isDigit)
	case c == '?':
		k = param
	case isDigit(c):
		k, end = number, scan(s, i, func(b byte) bool { return isDigit(b) || b == '.' })
	case isIdentStart(c):
		k, end = word, scan(s, i, isIdentChar)
	default:
		for _, op := range operators {
			if strings.HasPrefix(s[i:], op) {
				end = i + len(op)
				break
			}
		}
	}
	return token{kind: k, text: s[i:end], start: i, end: end}
}

// skipComment returns the end of a comment that starts at i, or i.
func skipComment(s string, i int) int {
	switch {
	case strings.HasPrefix(s[i:], "--"):
		if n := strings.IndexByte(s[i:], '\n'); n >= 0 {
			return i + n
		}
		return len(s)
	case strings.HasPrefix(s[i:], "/*"):
		if n := strings.Index(s[i+2:], "*/"); n >= 0 {
			return i + 2 + n + 2
		}
		return len(s)
	}
	return i
}

// closeQuote is the end of the literal opened by q at i; a doubled quote is
// the quote character itself.
func closeQuote(s string, i int, q byte) int {
	for j := i + 1; j < len(s); j++ {
		if s[j] != q {
			continue
		}
		if j+1 < len(s) && s[j+1] == q {
			j++
			continue
		}
		return j + 1
	}
	return len(s)
}

func scan(s string, i int, ok func(byte) bool) int {
	for i < len(s) && ok(s[i]) {
		i++
	}
	return i
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

func isIdentChar(c byte) bool { return isIdentStart(c) || c == '$' || isDigit(c) }

// at is the token at i, or the zero token when i is out of range, so a rule
// can look around a token without checking bounds first.
func at(toks []token, i int) token {
	if i < 0 || i >= len(toks) {
		return token{kind: -1}
	}
	return toks[i]
}

// closing is the index of the parenthesis that closes the one at open, or
// len(toks) when it is never closed.
func closing(toks []token, open int) int {
	for j := open + 1; j < len(toks); j++ {
		if toks[j].isPunct(")") && toks[j].depth == toks[open].depth {
			return j
		}
	}
	return len(toks)
}

// columnRef reads a column or table name that starts at i: name, or
// qualifier.name, quoted or not. It returns the index after it, and whether
// it was qualified; end == i means there is no name at i.
func columnRef(toks []token, i int) (end int, qualified bool) {
	if !at(toks, i).names() {
		return i, false
	}
	end = i + 1
	for at(toks, end).isPunct(".") && at(toks, end+1).names() {
		end, qualified = end+2, true
	}
	return end, qualified
}
