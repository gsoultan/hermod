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
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
)

// rule is a field's "show this field when" condition, as the builder saves it.
type rule struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value string `json:"value"`
}

// ruleOf is the field's rule, or false when it is always shown.
func ruleOf(f FormField) (rule, bool) {
	if f.DependsOn == "" {
		return rule{}, false
	}
	return rule{Field: f.DependsOn, Op: cmp.Or(f.Operator, "eq"), Value: ruleValue(f.Value)}, true
}

func ruleValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return fmt.Sprint(x)
	}
}

// shown reports whether a field's rule shows it, given the answers so far.
// A rule on a field that is itself hidden sees no answer.
func shown(f FormField, answers map[string]any) bool {
	r, ok := ruleOf(f)
	if !ok {
		return true
	}
	v, has := answers[r.Field]
	has = has && !blank(v)
	switch r.Op {
	case "set":
		return has
	case "unset":
		return !has
	case "eq":
		return has && answerText(v) == r.Value
	case "ne":
		return !has || answerText(v) != r.Value
	case "includes":
		return has && slices.Contains(answerList(v), r.Value)
	case "gt", "lt":
		return has && compared(r.Op, answerText(v), r.Value)
	}
	return true
}

// compared reports whether an answer is above ("gt") or below ("lt") the
// rule's value. Either one not being a number shows nothing.
func compared(op, answer, value string) bool {
	a, errA := strconv.ParseFloat(answer, 64)
	b, errB := strconv.ParseFloat(value, 64)
	if errA != nil || errB != nil {
		return false
	}
	if op == "gt" {
		return a > b
	}
	return a < b
}

func answerText(v any) string {
	if l := answerList(v); len(l) == 1 {
		return l[0]
	}
	return ruleValue(v)
}

func answerList(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			out = append(out, ruleValue(e))
		}
		return out
	}
	return []string{ruleValue(v)}
}

// ruleAttr is the rule as the page's script reads it.
func ruleAttr(f FormField) string {
	r, ok := ruleOf(f)
	if !ok {
		return ""
	}
	b, _ := json.Marshal(r)
	return string(b)
}

// hiddenFields are the fields whose rules hide them, given what was posted.
// A field hidden by its rule hides the fields whose rules look at it in
// turn, so it repeats until nothing changes; each round can only hide more.
func hiddenFields(fields []FormField, payload map[string]any) map[string]bool {
	hidden := map[string]bool{}
	for range len(fields) + 1 {
		seen := make(map[string]any, len(payload))
		for k, v := range payload {
			if !hidden[k] {
				seen[k] = v
			}
		}
		changed := false
		for _, f := range fields {
			if f.Name != "" && !hidden[f.Name] && !shown(f, seen) {
				hidden[f.Name] = true
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	return hidden
}

// askedFields are the fields a post was asked: those its rules do not hide.
func askedFields(fields []FormField, payload map[string]any) []FormField {
	hidden := hiddenFields(fields, payload)
	if len(hidden) == 0 {
		return fields
	}
	return slices.DeleteFunc(slices.Clone(fields), func(f FormField) bool { return hidden[f.Name] })
}
