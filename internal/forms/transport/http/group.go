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
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
)

// TableColumn is one column of a repeating group (saved as a table field).
type TableColumn struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Type    string   `json:"type"`
	Options []string `json:"options"`
}

// TableConfig is a repeating group's columns.
type TableConfig struct {
	Bordered bool          `json:"bordered"`
	Columns  []TableColumn `json:"columns"`
}

// groupRows are a repeating group's rows as posted: a JSON list of rows, or
// the page's flat keys items.0.qty, items.1.qty and so on. An index past the
// group's limit is refused rather than allocated.
func groupRows(f FormField, payload map[string]any, limit int) (map[int]map[string]any, error) {
	rows := map[int]map[string]any{}
	if list, ok := payload[f.Name].([]any); ok {
		if len(list) > limit {
			return nil, answerErr(f, "send up to %d rows", limit)
		}
		for i, r := range list {
			m, ok := r.(map[string]any)
			if !ok {
				return nil, answerErr(f, "each row must be a set of column values")
			}
			rows[i] = m
		}
		return rows, nil
	}
	prefix := f.Name + "."
	for k, v := range payload {
		rest, ok := strings.CutPrefix(k, prefix)
		if !ok {
			continue
		}
		idx, col, ok := strings.Cut(rest, ".")
		i, err := strconv.Atoi(idx)
		if !ok || err != nil || i < 0 {
			continue
		}
		if i >= limit {
			return nil, answerErr(f, "send up to %d rows", limit)
		}
		if rows[i] == nil {
			rows[i] = map[string]any{}
		}
		rows[i][col] = v
	}
	return rows, nil
}

// checkGroup checks a repeating group's rows cell by cell, by each column's
// type, and keeps the rows that carry anything.
func checkGroup(f FormField, payload, out map[string]any, maxText int) error {
	limit := maxTableRows
	if f.MaxRows > 0 && f.MaxRows < limit {
		limit = f.MaxRows
	}
	rows, err := groupRows(f, payload, limit)
	if err != nil {
		return err
	}
	var cols []TableColumn
	if f.Table != nil {
		cols = f.Table.Columns
	}
	idx := make([]int, 0, len(rows))
	for i := range rows {
		idx = append(idx, i)
	}
	slices.Sort(idx)
	kept := make([]any, 0, len(rows))
	for _, i := range idx {
		row, err := checkRow(f, cols, len(kept)+1, rows[i], maxText)
		if err != nil {
			return err
		}
		if len(row) > 0 {
			kept = append(kept, row)
		}
	}
	if len(kept) == 0 {
		if f.Required {
			return answerErr(f, "this field is required")
		}
		return nil
	}
	out[f.Name] = kept
	return nil
}

func checkRow(f FormField, cols []TableColumn, n int, raw map[string]any, maxText int) (map[string]any, error) {
	row := map[string]any{}
	for _, c := range cols {
		v, sent := raw[c.Key]
		if !sent || blank(v) {
			continue
		}
		cell := FormField{Name: c.Key, Label: fieldTitle(f) + ", row " + strconv.Itoa(n) + ", " + cmpText(c.Label, c.Key),
			Type: columnType(c.Type), Options: c.Options, MaxLength: 1000}
		clean, err := answerFor(cell, v, maxText)
		if err != nil {
			return nil, err
		}
		row[c.Key] = clean
	}
	return row, nil
}

func cmpText(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

// columnType maps a column's type onto the field type with the same rules.
func columnType(t string) string {
	switch t {
	case "select":
		return "one"
	case "timestamp":
		return "datetime"
	case "number", "date", "datetime", "one", "multiple":
		return t
	}
	return "text"
}

// maxSignatureBytes bounds a drawn signature, a small PNG.
const maxSignatureBytes = 300 << 10

// signature is the pad's drawing, posted as a PNG data URL and kept like an
// upload. Only a PNG is taken, judged by its bytes.
func signature(f FormField, s string) (Upload, error) {
	enc, ok := strings.CutPrefix(s, "data:image/png;base64,")
	if !ok || base64.StdEncoding.DecodedLen(len(enc)) > maxSignatureBytes {
		return Upload{}, answerErr(f, "sign in the box")
	}
	data, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || contentType(data) != "image/png" {
		return Upload{}, answerErr(f, "sign in the box")
	}
	sum := sha256.Sum256(data)
	return Upload{Name: "signature.png", Type: "image/png", Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:]), Data: enc}, nil
}

// calculations work out the form's calculated fields from the checked
// answers. Whatever a post sent for one is ignored.
func calculations(fields []FormField, out map[string]any) {
	for _, f := range fields {
		if f.Name == "" || !strings.EqualFold(f.Type, "calculated") {
			continue
		}
		decimals := 2
		if f.Decimals != nil {
			decimals = *f.Decimals
		}
		if v, ok := calculate(f.Formula, out, decimals); ok {
			out[f.Name] = v
		}
	}
}
