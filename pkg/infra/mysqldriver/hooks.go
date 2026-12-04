// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mysqldriver

import (
	"database/sql/driver"
	"reflect"
	"strconv"
	"time"

	"github.com/gsoultan/hermod/pkg/infra/sqlcompat"
)

// columnScanner is caduceus's column reader, which gives a temporal column's
// text exactly as the server sent it, or as go-sql-driver formatted it from
// the binary protocol.
type columnScanner interface {
	ScanColumn(scanCtx driver.ScanContext, index int, dest any) error
}

// hooks keep the values go-sql-driver read and bound.
func hooks(opts Options) sqlcompat.Hooks {
	return sqlcompat.Hooks{
		Arg:      func(v any) (any, bool) { return bindTime(v, opts.Location) },
		Result:   func(rows driver.Rows, prepared bool) sqlcompat.RowFixer { return fixer(rows, opts.ParseTime, prepared) },
		TypeName: typeName,
	}
}

// typeName undoes caduceus calling YEAR, which MySQL flags unsigned,
// "UNSIGNED YEAR": go-sql-driver said "YEAR", and type names decide how a
// column is decoded downstream.
func typeName(name string) string {
	if name == "UNSIGNED YEAR" {
		return "YEAR"
	}
	return name
}

type fix uint8

const (
	keep fix = iota
	asText
	asFloat32
	asUint64
)

func columnFix(typeName string, parseTime, prepared bool) fix {
	switch typeName {
	case "DATE", "DATETIME", "TIMESTAMP":
		if !parseTime {
			return asText
		}
	case "FLOAT", "UNSIGNED FLOAT":
		return asFloat32
	case "UNSIGNED BIGINT":
		if !prepared {
			return asUint64
		}
	}
	return keep
}

// fixer puts back what go-sql-driver read:
//
//   - DATE, DATETIME and TIMESTAMP as text such as "2024-01-02 03:04:05"
//     unless parseTime is set, which no connector Hermod builds sets. A
//     zero date stays "0000-00-00 00:00:00", which a time.Time cannot hold.
//   - FLOAT as a float32: as a float64 a FLOAT 0.1 marshals as
//     0.10000000149011612.
//   - BIGINT UNSIGNED above the int64 range as a uint64, not its digits,
//     from a plain query. From a prepared one go-sql-driver gave the digits,
//     as caduceus does.
func fixer(rows driver.Rows, parseTime, prepared bool) sqlcompat.RowFixer {
	named, ok := rows.(driver.RowsColumnTypeDatabaseTypeName)
	if !ok {
		return nil
	}
	n := len(rows.Columns())
	fixes := make([]fix, n)
	fixAny := false
	for i := range n {
		fixes[i] = columnFix(named.ColumnTypeDatabaseTypeName(i), parseTime, prepared)
		fixAny = fixAny || fixes[i] != keep
	}
	if !fixAny {
		return nil
	}
	scanner, _ := rows.(columnScanner)
	return func(dest []driver.Value) error {
		for i, f := range fixes {
			if f == keep || dest[i] == nil {
				continue
			}
			v, err := apply(f, dest[i], scanner, i)
			if err != nil {
				return err
			}
			dest[i] = v
		}
		return nil
	}
}

func apply(f fix, v driver.Value, scanner columnScanner, i int) (driver.Value, error) {
	switch f {
	case asText:
		if _, ok := v.(time.Time); !ok || scanner == nil {
			return v, nil
		}
		var text []byte
		if err := scanner.ScanColumn(driver.ScanContext{}, i, &text); err != nil {
			return nil, err
		}
		return text, nil
	case asFloat32:
		if f64, ok := v.(float64); ok {
			return float32(f64), nil
		}
	case asUint64:
		if b, ok := v.([]byte); ok {
			if u, err := strconv.ParseUint(string(b), 10, 64); err == nil {
				return u, nil
			}
		}
	}
	return v, nil
}

// bindTime binds a time.Time as go-sql-driver did, as text in loc:
// "2006-01-02 15:04:05.999999999", or the date alone at midnight, and
// "0000-00-00" for the zero time. Sent as a DATETIME instead, as caduceus
// sends it, a time stored into a VARCHAR column loses its fraction.
func bindTime(v any, loc *time.Location) (any, bool) {
	if valuer, ok := v.(driver.Valuer); ok {
		if rv := reflect.ValueOf(valuer); rv.Kind() == reflect.Pointer && rv.IsNil() {
			return v, false
		}
		resolved, err := valuer.Value()
		if err != nil {
			return v, false
		}
		if t, ok := resolved.(time.Time); ok {
			return formatTime(t, loc)
		}
		return v, false
	}
	t, ok := v.(time.Time)
	if !ok {
		return v, false
	}
	return formatTime(t, loc)
}

func formatTime(t time.Time, loc *time.Location) (any, bool) {
	if t.IsZero() {
		return "0000-00-00", true
	}
	t = t.In(loc)
	if y := t.Year(); y < 1 || y > 9999 {
		return t, false
	}
	h, m, s := t.Clock()
	if h == 0 && m == 0 && s == 0 && t.Nanosecond() == 0 {
		return t.Format(time.DateOnly), true
	}
	return t.Format("2006-01-02 15:04:05.999999999"), true
}
