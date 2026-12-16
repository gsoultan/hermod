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
	"encoding/json"
	"fmt"
	"strings"
)

// parseFile reads one file in the format its contents, name or the node say.
func parseFile(in fileInput, spec readFileSpec) (any, error) {
	zr, err := openZip(in.data, spec)
	if err != nil {
		return nil, err
	}
	format, err := fileFormat(in, spec, zr)
	if err != nil {
		return nil, err
	}
	text := bytes.TrimPrefix(in.data, utf8BOM)
	switch format {
	case "xlsx":
		return readXLSX(zr, spec)
	case "ods":
		return readODS(zr, spec)
	case "docx":
		return readDOCX(zr, spec)
	case "csv", "tsv":
		return readCSV(text, format, spec)
	case "json":
		var out any
		if err := json.Unmarshal(text, &out); err != nil {
			return nil, fmt.Errorf("invalid json: %w", err)
		}
		return out, nil
	case "ndjson":
		return readNDJSON(text, spec)
	case "xml":
		return parseXML(text)
	default:
		return strings.ToValidUTF8(string(text), "�"), nil
	}
}

// readNDJSON reads one JSON value per line, skipping blank lines.
func readNDJSON(text []byte, spec readFileSpec) (any, error) {
	out := []any{}
	for i, line := range bytes.Split(text, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		if len(out) >= spec.maxRows {
			return nil, rowsOverLimit(spec)
		}
		var v any
		if err := json.Unmarshal(line, &v); err != nil {
			return nil, fmt.Errorf("invalid json on line %d: %w", i+1, err)
		}
		out = append(out, v)
	}
	return out, nil
}

func rowsOverLimit(spec readFileSpec) error {
	return fmt.Errorf("it has more than the %d rows this step reads", spec.maxRows)
}
