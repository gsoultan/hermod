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
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// DefaultMaxTextLength is the longest text answer a field takes when neither
// the field nor the form sets a length.
const DefaultMaxTextLength = 5000

// internalKeys are what the form page and its spam checks add to a post. They
// are not answers and are never stored.
var internalKeys = []string{"website", "hf_token", "hf_issued", "cf-turnstile-response"}

// errAnswer is an answer that breaks its field's rules; its text names the
// field and is safe to show the visitor.
type errAnswer struct{ msg string }

func (e errAnswer) Error() string { return e.msg }

func answerErr(f FormField, format string, a ...any) error {
	return errAnswer{msg: fieldTitle(f) + ": " + fmt.Sprintf(format, a...)}
}

func fieldTitle(f FormField) string {
	if f.Label != "" {
		return f.Label
	}
	return f.Name
}

// checkAnswers applies the builder's rules to what was posted and returns
// what may be stored: the form's own answers, plus the query parameters the
// form lists to keep. The browser enforces the same rules, but anything can
// post to the form's URL without the browser.
//
// A form that defines no fields keeps whatever was sent, less the spam-check
// keys: it has nothing to check against.
func checkAnswers(fields []FormField, payload map[string]any, keep []string, maxText int) (map[string]any, error) {
	out := make(map[string]any, len(payload))
	if len(fields) == 0 {
		for k, v := range payload {
			if !slices.Contains(internalKeys, k) {
				out[k] = v
			}
		}
		return out, nil
	}
	for _, k := range keep {
		if v, ok := payload[k]; ok && !slices.Contains(internalKeys, k) {
			if _, scalar := v.(string); scalar {
				out[k] = v
			}
		}
	}
	for _, f := range askedFields(fields, payload) {
		if err := checkField(f, payload, out, maxText); err != nil {
			return nil, err
		}
	}
	calculations(askedFields(fields, payload), out)
	return out, nil
}

// carriesNoTextAnswer: layout carries no answer, and an upload arrives as a file, not a posted value.
func carriesNoTextAnswer(t string) bool {
	switch strings.ToLower(t) {
	case "heading", "text_block", "divider", "page_break", "image", "file", "calculated":
		return true
	}
	return false
}

func checkField(f FormField, payload, out map[string]any, maxText int) error {
	if f.Name == "" || carriesNoTextAnswer(f.Type) {
		return nil
	}
	if strings.EqualFold(f.Type, "table") {
		return checkGroup(f, payload, out, maxText)
	}
	if strings.EqualFold(f.Type, "date_range") {
		for _, part := range []string{f.Name + "_start", f.Name + "_end"} {
			if err := checkOne(FormField{Name: part, Label: f.Label, Type: "date", Required: f.Required}, payload, out, maxText); err != nil {
				return err
			}
		}
		return nil
	}
	return checkOne(f, payload, out, maxText)
}

func blank(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	case []string:
		return len(x) == 0
	}
	return false
}

func checkOne(f FormField, payload, out map[string]any, maxText int) error {
	v, sent := payload[f.Name]
	if !sent || blank(v) {
		if f.Required {
			return answerErr(f, "this field is required")
		}
		return nil
	}
	clean, err := answerFor(f, v, maxText)
	if err != nil {
		return err
	}
	out[f.Name] = clean
	return nil
}

// scalarAnswers checks the field types that take one value, by type. A
// type not listed is free text.
var scalarAnswers = map[string]func(FormField, string) (any, error){
	"consent":   func(f FormField, s string) (any, error) { return consent(f, s) },
	"phone":     func(f FormField, s string) (any, error) { return phone(f, s) },
	"url":       func(f FormField, s string) (any, error) { return webAddress(f, s) },
	"rating":    rating,
	"signature": func(f FormField, s string) (any, error) { return signature(f, s) },
	"email":     func(f FormField, s string) (any, error) { return emailAddress(f, s) },
	"number":    number,
	"scale":     number,
	"one":       offeredOption,
	"date":      func(f FormField, s string) (any, error) { return dated(f, s, "2006-01-02") },
	"datetime": func(f FormField, s string) (any, error) {
		return dated(f, s, "2006-01-02T15:04", "2006-01-02T15:04:05", time.RFC3339)
	},
	"hidden": func(f FormField, s string) (any, error) {
		return text(FormField{Name: f.Name, Label: f.Label, MaxLength: 500}, s, 500)
	},
}

func answerFor(f FormField, v any, maxText int) (any, error) {
	kind := strings.ToLower(f.Type)
	if kind == "multiple" {
		return choices(f, v)
	}
	s, ok := scalarText(v)
	if !ok {
		return nil, answerErr(f, "send a single value")
	}
	if check, ok := scalarAnswers[kind]; ok {
		return check(f, s)
	}
	return text(f, s, maxText)
}

func offeredOption(f FormField, s string) (any, error) {
	if len(f.Options) > 0 && !slices.Contains(f.Options, s) {
		return nil, answerErr(f, "choose one of the options offered")
	}
	return s, nil
}

// scalarText is a single posted value as text. Numbers and booleans arrive
// that way from JSON; objects and lists are not a single answer.
func scalarText(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case json.Number:
		return x.String(), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(x), true
	}
	return "", false
}

func text(f FormField, s string, maxText int) (string, error) {
	limit := cmpOr(f.MaxLength, maxText, DefaultMaxTextLength)
	n := utf8.RuneCountInString(s)
	if !utf8.ValidString(s) {
		return "", answerErr(f, "the text is not valid UTF-8")
	}
	if n > limit {
		return "", answerErr(f, "use at most %d characters", limit)
	}
	if f.MinLength > 0 && n < f.MinLength {
		return "", answerErr(f, "use at least %d characters", f.MinLength)
	}
	return s, nil
}

func emailAddress(f FormField, s string) (string, error) {
	s = strings.TrimSpace(s)
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s || len(s) > 254 || strings.ContainsAny(s, "\r\n") {
		return "", answerErr(f, "enter a valid email address")
	}
	return s, nil
}

// maxSafeInteger is the largest integer a JavaScript number holds exactly.
const maxSafeInteger = 1<<53 - 1

// number checks a number answer and gives it back as a JSON number, or as its
// own text when a float64 — what JavaScript and most JSON readers turn it
// into — would change its digits: an integer past 2^53, or a decimal longer
// than a double keeps. Rounding an account number or an ID is a wrong answer
// stored without a word.
func number(f FormField, s string) (any, error) {
	s = strings.TrimSpace(s)
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || strings.ContainsAny(s, "xXpP_") {
		return nil, answerErr(f, "enter a number")
	}
	if strings.EqualFold(f.NumberKind, "integer") && !isInteger(s) {
		return nil, answerErr(f, "enter a whole number")
	}
	lo, hi := f.Min, f.Max
	if strings.EqualFold(f.Type, "scale") && lo == 0 && hi == 0 {
		lo, hi = 1, 10
	}
	if hi > lo && (n < lo || n > hi) {
		return nil, answerErr(f, "enter a number from %v to %v", lo, hi)
	}
	if !exactAsFloat(s, n) {
		return s, nil
	}
	return json.Number(strconv.FormatFloat(n, 'f', -1, 64)), nil
}

// isInteger: digits only, after an optional sign. "1e3" is a whole number but
// not how a person writes one, and "1.0" is a decimal.
func isInteger(s string) bool {
	s = strings.TrimPrefix(strings.TrimPrefix(s, "-"), "+")
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// exactAsFloat reports whether n, written back out, is the number s spelled.
func exactAsFloat(s string, n float64) bool {
	if isInteger(s) {
		return math.Abs(n) <= maxSafeInteger
	}
	want, err1 := new(big.Float).SetPrec(512).SetString(s)
	if !err1 {
		return false
	}
	return want.Cmp(new(big.Float).SetPrec(512).SetFloat64(n)) == 0
}

func dated(f FormField, s string, layouts ...string) (string, error) {
	for _, l := range layouts {
		if _, err := time.Parse(l, s); err == nil {
			return s, nil
		}
	}
	return "", answerErr(f, "enter a valid date")
}

func choices(f FormField, v any) ([]string, error) {
	var picked []string
	switch x := v.(type) {
	case string:
		picked = []string{x}
	case []string:
		picked = x
	case []any:
		for _, e := range x {
			s, ok := e.(string)
			if !ok {
				return nil, answerErr(f, "choose from the options offered")
			}
			picked = append(picked, s)
		}
	default:
		return nil, answerErr(f, "choose from the options offered")
	}
	for _, p := range picked {
		if len(f.Options) > 0 && !slices.Contains(f.Options, p) {
			return nil, answerErr(f, "choose from the options offered")
		}
	}
	return picked, nil
}

// maxTableRows bounds a repeating group, which is otherwise a list of any length.
const maxTableRows = 500

func cmpOr(vals ...int) int {
	for _, v := range vals {
		if v > 0 {
			return v
		}
	}
	return 0
}
