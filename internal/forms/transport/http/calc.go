// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package http

import (
	"math"
	"strconv"
	"strings"
)

// A calculated field's formula: numbers, field names, + - * / and
// parentheses, and sum(group.column ...) over a repeating group's rows. It is
// worked out by the server from the stored answers, so a visitor cannot
// choose the total; the page works out the same formula only to show it.
const (
	maxFormulaLen   = 500
	maxFormulaDepth = 32
)

type calcNode struct {
	op          byte // 'n' number, 'r' field, 'c' group column, 'u' minus, 's' sum, or + - * /
	num         float64
	name, col   string
	left, right *calcNode
}

type calcParser struct {
	toks  []string
	pos   int
	depth int
	inSum bool
	group string
}

// calculate works out a formula over the answers. It reports false when the
// formula cannot be read or has no finite result, such as a division by zero.
func calculate(formula string, answers map[string]any, decimals int) (float64, bool) {
	toks, ok := tokenize(formula)
	if !ok {
		return 0, false
	}
	p := &calcParser{toks: toks}
	n, ok := p.expr()
	if !ok || p.pos != len(toks) {
		return 0, false
	}
	v, ok := n.eval(answers, nil)
	if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	scale := math.Pow(10, float64(min(max(decimals, 0), 10)))
	return math.Round(v*scale) / scale, true
}

func tokenize(s string) ([]string, bool) {
	if len(s) > maxFormulaLen {
		return nil, false
	}
	var toks []string
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t':
			i++
		case strings.IndexByte("+-*/(),", c) >= 0:
			toks = append(toks, string(c))
			i++
		case c >= '0' && c <= '9' || c == '.':
			j := numberEnd(s, i)
			toks = append(toks, s[i:j])
			i = j
		case isNameByte(c, true):
			j := nameEnd(s, i)
			toks = append(toks, s[i:j])
			i = j
		default:
			return nil, false
		}
	}
	return toks, true
}

// numberEnd is where the number starting at i ends: digits, a point, and an
// exponent with its sign.
func numberEnd(s string, i int) int {
	j := i
	for j < len(s) && inNumber(s, i, j) {
		j++
	}
	return j
}

func inNumber(s string, start, j int) bool {
	c := s[j]
	if c >= '0' && c <= '9' || c == '.' || c == 'e' || c == 'E' {
		return true
	}
	return (c == '+' || c == '-') && j > start && (s[j-1] == 'e' || s[j-1] == 'E')
}

// nameEnd is where the name starting at i ends; a point joins a group to
// its column.
func nameEnd(s string, i int) int {
	j := i
	for j < len(s) && (isNameByte(s[j], false) || s[j] == '.') {
		j++
	}
	return j
}

func isNameByte(c byte, first bool) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || !first && c >= '0' && c <= '9'
}

func (p *calcParser) peek() string {
	if p.pos < len(p.toks) {
		return p.toks[p.pos]
	}
	return ""
}

func (p *calcParser) expr() (*calcNode, bool) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxFormulaDepth {
		return nil, false
	}
	left, ok := p.term()
	for ok && (p.peek() == "+" || p.peek() == "-") {
		op := p.toks[p.pos][0]
		p.pos++
		var right *calcNode
		right, ok = p.term()
		left = &calcNode{op: op, left: left, right: right}
	}
	return left, ok
}

func (p *calcParser) term() (*calcNode, bool) {
	left, ok := p.factor()
	for ok && (p.peek() == "*" || p.peek() == "/") {
		op := p.toks[p.pos][0]
		p.pos++
		var right *calcNode
		right, ok = p.factor()
		left = &calcNode{op: op, left: left, right: right}
	}
	return left, ok
}

func (p *calcParser) factor() (*calcNode, bool) {
	t := p.peek()
	if t == "" {
		return nil, false
	}
	p.pos++
	switch {
	case t == "-":
		n, ok := p.factor()
		return &calcNode{op: 'u', left: n}, ok
	case t == "(":
		return p.parenthesised()
	case t == "sum" && p.peek() == "(" && !p.inSum:
		return p.sum()
	case t[0] >= '0' && t[0] <= '9' || t[0] == '.':
		v, err := strconv.ParseFloat(t, 64)
		return &calcNode{op: 'n', num: v}, err == nil
	case isNameByte(t[0], true):
		return p.reference(t)
	}
	return nil, false
}

// parenthesised is the expression after an opening bracket, up to its
// closing one.
func (p *calcParser) parenthesised() (*calcNode, bool) {
	n, ok := p.expr()
	if !ok || p.peek() != ")" {
		return nil, false
	}
	p.pos++
	return n, true
}

// sum is sum(...) over the rows of one repeating group: every column inside
// must belong to the same group, and sums do not nest.
func (p *calcParser) sum() (*calcNode, bool) {
	p.pos++
	p.inSum, p.group = true, ""
	n, ok := p.expr()
	p.inSum = false
	if !ok || p.peek() != ")" || p.group == "" {
		return nil, false
	}
	p.pos++
	return &calcNode{op: 's', left: n, name: p.group}, true
}

// reference is a field, or inside sum() a column of one repeating group.
func (p *calcParser) reference(t string) (*calcNode, bool) {
	group, col, isCol := strings.Cut(t, ".")
	if !isCol {
		return &calcNode{op: 'r', name: t}, true
	}
	if !p.inSum || col == "" || strings.Contains(col, ".") || (p.group != "" && p.group != group) {
		return nil, false
	}
	p.group = group
	return &calcNode{op: 'c', name: group, col: col}, true
}

func (n *calcNode) eval(answers map[string]any, row map[string]any) (float64, bool) {
	switch n.op {
	case 'n':
		return n.num, true
	case 'r':
		return numeric(answers[n.name]), true
	case 'c':
		return numeric(row[n.col]), row != nil
	case 'u':
		v, ok := n.left.eval(answers, row)
		return -v, ok
	case 's':
		rows, _ := answers[n.name].([]any)
		total := 0.0
		for _, r := range rows {
			m, _ := r.(map[string]any)
			v, ok := n.left.eval(answers, m)
			if !ok {
				return 0, false
			}
			total += v
		}
		return total, true
	}
	a, okA := n.left.eval(answers, row)
	b, okB := n.right.eval(answers, row)
	if !okA || !okB {
		return 0, false
	}
	switch n.op {
	case '+':
		return a + b, true
	case '-':
		return a - b, true
	case '*':
		return a * b, true
	}
	if b == 0 {
		return 0, false
	}
	return a / b, true
}

// numeric is an answer as a number; a missing or non-numeric answer counts
// as nothing.
func numeric(v any) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(answerText(v)), 64)
	if err != nil {
		return 0
	}
	return f
}
