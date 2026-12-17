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
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/transformer"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
)

func init() {
	transformer.Register("read_file", &ReadFile{})
}

// Bounds on one file. The file, and the rows read from it, are held in
// memory for the rest of the record's journey.
const (
	defaultFileMB   = 10
	maxFileMB       = 64
	defaultFileRows = 10_000
	maxFileRows     = 100_000
	// zipInflation bounds what a zip-based document (Excel, OpenDocument,
	// Word) may inflate to, as a multiple of the file size limit.
	zipInflation = 10
	// maxInflatedBytes caps that whatever the size limit: a 64 MB workbook
	// may not become 640 MB in memory.
	maxInflatedBytes = 256 << 20
)

// ReadFile reads an uploaded file into structure: the rows of a spreadsheet
// or CSV, a JSON or XML document, or the text of a text or Word file.
//
// The field may hold what the form source delivers for an upload field (a
// list of {name, type, size, sha256, data} with data in base64), one such
// object, a base64 string, plain text, or bytes.
//
// Config:
//   - field: the field holding the file. Required.
//   - files: "first" (default) or "all". With all, the results are joined
//     and each row that is an object gets "_file", the file's name.
//   - format: "auto" (default: by contents, then name, then type), "xlsx",
//     "ods", "csv", "tsv", "json", "ndjson", "xml", "text" or "docx".
//   - sheet: the sheet to read, by name; empty is the first.
//   - headerRow: the row naming the columns, counted from 1 (default); 0
//     when there is none, which gives lists of values instead of objects.
//   - delimiter: for CSV; detected from the first line when empty.
//   - typedCells: numbers, booleans and dates keep their type (default);
//     false makes every cell text. CSV cells are always text.
//   - skipEmptyRows: leave out rows with no value (default true).
//   - targetField: where the result goes, default "rows".
//   - dropContents: remove the base64 of each file read (default true).
//   - maxSizeMB: the largest file read, default 10, at most 64.
//   - maxRows: rows read below the header, default 10,000, at most 100,000.
type ReadFile struct{}

// readFileSpec is a node's config, read and bounded once per record.
type readFileSpec struct {
	field, files, format, sheet, delimiter, target string
	headerRow, maxRows                             int
	maxBytes                                       int64
	typed, skipEmpty, dropContents                 bool
}

func (r *ReadFile) Transform(_ context.Context, msg hermod.Message, config map[string]any) (hermod.Message, error) {
	if msg == nil {
		return nil, nil
	}
	spec := readFileConfig(config)
	if spec.field == "" {
		return msg, errors.New("read_file: choose the field holding the file")
	}
	inputs, err := fileInputs(evaluator.GetMsgRawValByPath(msg, spec.field), spec)
	if err != nil {
		return msg, fmt.Errorf("read_file: %s: %w", spec.field, err)
	}
	if spec.files != "all" && len(inputs) > 1 {
		inputs = inputs[:1]
	}
	out, err := readInputs(inputs, spec)
	if err != nil {
		return msg, fmt.Errorf("read_file: %w", err)
	}
	if spec.dropContents {
		dropContents(msg, inputs)
	}
	msg.SetData(spec.target, out)
	return msg, nil
}

func readFileConfig(config map[string]any) readFileSpec {
	mb := defaultFileMB * 1.0
	if f, ok := evaluator.ToFloat64(config["maxSizeMB"]); ok && f > 0 {
		mb = min(f, maxFileMB)
	}
	header := 1
	if n, ok := evaluator.ToInt64(config["headerRow"]); ok && n >= 0 {
		header = int(n)
	}
	return readFileSpec{
		field:        configString(config, "field", ""),
		files:        strings.ToLower(configString(config, "files", "first")),
		format:       strings.ToLower(configString(config, "format", "auto")),
		sheet:        configString(config, "sheet", ""),
		delimiter:    configString(config, "delimiter", ""),
		target:       configString(config, "targetField", "rows"),
		headerRow:    header,
		maxRows:      min(configInt(config, "maxRows", defaultFileRows), maxFileRows),
		maxBytes:     int64(mb * (1 << 20)),
		typed:        configBool(config, "typedCells", true),
		skipEmpty:    configBool(config, "skipEmptyRows", true),
		dropContents: configBool(config, "dropContents", true),
	}
}

// configBool reads a switch the editor saves as a bool and an imported
// bundle may hold as text; unset is def.
func configBool(config map[string]any, key string, def bool) bool {
	v, ok := config[key]
	if !ok || v == nil || v == "" {
		return def
	}
	return evaluator.ToBool(v)
}

// readInputs reads every file. One file's result is returned as it is; with
// several, list results are joined and each object row names its file.
func readInputs(inputs []fileInput, spec readFileSpec) (any, error) {
	if len(inputs) == 0 {
		return []any{}, nil
	}
	if spec.files != "all" {
		return readOne(inputs[0], spec)
	}
	joined := []any{}
	for _, in := range inputs {
		v, err := readOne(in, spec)
		if err != nil {
			return nil, err
		}
		joined = appendTagged(joined, v, in.name)
	}
	return joined, nil
}

func readOne(in fileInput, spec readFileSpec) (any, error) {
	v, err := parseFile(in, spec)
	if err != nil {
		return nil, fmt.Errorf("%s could not be read: %w", in.label(), err)
	}
	return v, nil
}

func appendTagged(joined []any, v any, name string) []any {
	list, ok := v.([]any)
	if !ok {
		return append(joined, map[string]any{"_file": name, "value": v})
	}
	for _, row := range list {
		if obj, isObj := row.(map[string]any); isObj {
			obj["_file"] = name
		}
		joined = append(joined, row)
	}
	return joined
}

// dropContents removes the base64 from each upload object read. The objects
// are the message's own maps, so the change is the message's.
func dropContents(msg hermod.Message, inputs []fileInput) {
	dropped := false
	for _, in := range inputs {
		if in.object != nil {
			delete(in.object, "data")
			dropped = true
		}
	}
	if pi, ok := msg.(payloadInvalidator); ok && dropped {
		pi.ClearCachedPayload()
	}
}
