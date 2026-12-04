// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package chdriver

import (
	"math"
	"strconv"
	"strings"
	"time"
)

// Coerce returns the value to append to a column of type columnType in place
// of v, so that a batch insert accepts what clickhouse-go accepted.
//
// Hermod's messages are JSON, so every number in them is a float64 and an
// absent field is nil. clickhouse-go truncated a float64 into an integer
// column and wrote a non-Nullable column's default for nil; caduceus refuses
// both. A ClickHouse sink mapping a message onto an Int64 column, or one with
// a field some messages leave out, would have failed every batch.
//
// What clickhouse-go refused is left for caduceus to judge, which accepts
// more: "7" into an Int64, for one.
func Coerce(v any, columnType string) any {
	base, nullable := unwrap(columnType)
	if v == nil {
		if nullable {
			return nil
		}
		if zero, ok := zeroValue(base); ok {
			return zero
		}
		return nil
	}
	switch x := v.(type) {
	case float64:
		return truncate(x, base)
	case float32:
		return truncate(float64(x), base)
	case []any:
		if inner, ok := strings.CutPrefix(base, "Array("); ok {
			element := strings.TrimSuffix(inner, ")")
			out := make([]any, len(x))
			for i, e := range x {
				out[i] = Coerce(e, element)
			}
			return out
		}
	case int64:
		return ticks(x, base, v)
	case int:
		return ticks(int64(x), base, v)
	}
	return v
}

// unwrap strips LowCardinality and Nullable, reporting whether the column
// takes NULL.
func unwrap(t string) (string, bool) {
	t = strings.TrimSpace(t)
	if inner, ok := strings.CutPrefix(t, "LowCardinality("); ok {
		t = strings.TrimSuffix(inner, ")")
	}
	if inner, ok := strings.CutPrefix(t, "Nullable("); ok {
		return strings.TrimSuffix(inner, ")"), true
	}
	return t, false
}

func isInt(base string) bool   { return strings.HasPrefix(base, "Int") }
func isUint(base string) bool  { return strings.HasPrefix(base, "UInt") }
func isFloat(base string) bool { return strings.HasPrefix(base, "Float") }

// truncate is clickhouse-go's conversion of a float into an integer
// column: toward zero.
func truncate(f float64, base string) any {
	switch {
	case isUint(base) && f >= 0 && f < math.MaxUint64:
		return uint64(f)
	case isInt(base) && f >= math.MinInt64 && f < math.MaxInt64:
		return int64(f)
	}
	return f
}

// ticks reads an integer for a DateTime64(p) as clickhouse-go did, in units
// of its precision, where caduceus reads seconds.
func ticks(n int64, base string, v any) any {
	inner, ok := strings.CutPrefix(base, "DateTime64(")
	if !ok {
		return v
	}
	digits, _, _ := strings.Cut(strings.TrimSuffix(inner, ")"), ",")
	p, err := strconv.Atoi(strings.TrimSpace(digits))
	if err != nil || p < 0 || p > 9 {
		return v
	}
	scale := int64(math.Pow10(9 - p))
	return time.Unix(0, n*scale).UTC()
}

var epoch = time.Unix(0, 0).UTC()

// zeroValue is the default clickhouse-go wrote for nil into a column of
// type base that takes no NULL.
func zeroValue(base string) (any, bool) {
	switch {
	case isInt(base), isUint(base), strings.HasPrefix(base, "Decimal"):
		return int64(0), true
	case isFloat(base):
		return float64(0), true
	case base == "Bool":
		return false, true
	case base == "String", strings.HasPrefix(base, "FixedString"):
		return "", true
	case strings.HasPrefix(base, "Date"):
		return epoch, true
	case base == "UUID":
		return "00000000-0000-0000-0000-000000000000", true
	case base == "IPv4":
		return "0.0.0.0", true
	case base == "IPv6":
		return "::", true
	case strings.HasPrefix(base, "Array("):
		return []any{}, true
	case strings.HasPrefix(base, "Map("):
		return map[string]any{}, true
	}
	return nil, false
}
