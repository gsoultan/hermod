// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package structure

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// maxFileCells bounds the cells read from one file, whatever its shape. Rows
// are bounded by maxRows, but an OpenDocument sheet can repeat one cell
// sixteen thousand times across a row.
const maxFileCells = 4_000_000

// tableBuilder turns a table's rows, as a reader yields them, into the rows
// read_file returns: objects keyed by the header row's names, or lists of
// values when there is no header row. Rows are taken one at a time, so no
// reader holds the whole table twice, and a reader may reuse its row buffer:
// what the builder keeps it copies.
type tableBuilder struct {
	spec   readFileSpec
	header []string
	out    []any
	seen   int // rows taken, the header and those above it included
	cells  int
}

func newTableBuilder(spec readFileSpec) *tableBuilder {
	return &tableBuilder{spec: spec, out: []any{}}
}

// add takes the next row. A nil or empty row is a blank row.
func (b *tableBuilder) add(row []any) error {
	b.seen++
	if b.seen > b.spec.headerRow+b.spec.maxRows {
		return rowsOverLimit(b.spec)
	}
	if b.cells += len(row); b.cells > maxFileCells {
		return fmt.Errorf("it has more than the %d cells this step reads", maxFileCells)
	}
	switch {
	case b.seen < b.spec.headerRow:
		return nil
	case b.seen == b.spec.headerRow:
		b.header = headerNames(row)
		return nil
	case b.spec.skipEmpty && emptyRow(row):
		return nil
	}
	b.out = append(b.out, b.row(row))
	return nil
}

func (b *tableBuilder) row(row []any) any {
	if b.spec.headerRow == 0 {
		return slices.Clone(row)
	}
	obj := make(map[string]any, len(b.header))
	for i, h := range b.header {
		var v any
		if i < len(row) {
			v = row[i]
		}
		obj[h] = v
	}
	for i := len(b.header); i < len(row); i++ {
		if row[i] != nil {
			obj["column_"+strconv.Itoa(i+1)] = row[i]
		}
	}
	return obj
}

// headerNames names every column: a blank header cell is column_N, and a
// name used twice gets _N, N being the column's place counted from 1.
func headerNames(row []any) []string {
	names := make([]string, len(row))
	seen := make(map[string]bool, len(row))
	for i, c := range row {
		name := strings.TrimSpace(cellText(c))
		switch {
		case name == "":
			name = "column_" + strconv.Itoa(i+1)
		case seen[name]:
			name += "_" + strconv.Itoa(i+1)
		}
		seen[name] = true
		names[i] = name
	}
	return names
}

func cellText(c any) string {
	switch c := c.(type) {
	case nil:
		return ""
	case string:
		return c
	}
	return fmt.Sprint(c)
}

func emptyRow(row []any) bool {
	for _, c := range row {
		if s, isText := c.(string); c != nil && (!isText || s != "") {
			return false
		}
	}
	return true
}

// readCSV reads CSV or TSV. Rows may differ in length; cells stay text. The
// reader's record and the row buffer are reused from row to row.
func readCSV(text []byte, format string, spec readFileSpec) (any, error) {
	r := csv.NewReader(bytes.NewReader(text))
	r.Comma = csvDelimiter(text, format, spec.delimiter)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.ReuseRecord = true
	b := newTableBuilder(spec)
	var row []any
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			return b.out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("invalid csv: %w", err)
		}
		row = row[:0]
		for _, v := range rec {
			row = append(row, csvCell(v))
		}
		if err := b.add(row); err != nil {
			return nil, err
		}
	}
}

func csvCell(v string) any {
	if v == "" {
		return nil
	}
	return v
}

// csvDelimiter is the node's delimiter, a tab for TSV, or else whichever of
// , ; tab | appears most in the first line.
func csvDelimiter(text []byte, format, set string) rune {
	switch {
	case set == "tab" || set == `\t` || (set == "" && format == "tsv"):
		return '\t'
	case set != "":
		return []rune(set)[0]
	}
	first, _, _ := bytes.Cut(text, []byte("\n"))
	best, bestN := ',', 0
	for _, d := range []byte{',', ';', '\t', '|'} {
		if n := bytes.Count(first, []byte{d}); n > bestN {
			best, bestN = rune(d), n
		}
	}
	return best
}
