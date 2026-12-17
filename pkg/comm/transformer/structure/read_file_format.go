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
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

// fileFormats are the formats read_file reads.
var fileFormats = []string{"xlsx", "ods", "csv", "tsv", "json", "ndjson", "xml", "text", "docx"}

// zipFormats are the formats that are zip archives.
var zipFormats = map[string]string{"xlsx": "an Excel workbook", "ods": "an OpenDocument sheet", "docx": "a Word document"}

var (
	pdfMagic = []byte("%PDF-")
	oleMagic = []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")
	utf8BOM  = []byte("\xef\xbb\xbf")
)

// fileFormat decides how a file is read: as the node says, or else by its
// contents, then its name, then its type. Contents come first because a
// name is only what the sender typed: a workbook renamed .csv is still a
// workbook.
func fileFormat(in fileInput, spec readFileSpec, zr *zip.Reader) (string, error) {
	if spec.format != "auto" {
		return chosenFormat(spec.format, zr)
	}
	switch {
	case bytes.HasPrefix(in.data, pdfMagic):
		return "", errors.New("PDF is not a format this step reads")
	case bytes.HasPrefix(in.data, oleMagic):
		return "", errors.New("old Excel (.xls) and Word (.doc) files are not read; save it as .xlsx or .docx")
	case zr != nil:
		return zipFormat(zr)
	}
	if f, ok := formatByName(in.name); ok {
		if desc, isZipFormat := zipFormats[f]; isZipFormat {
			return "", fmt.Errorf("it is named like %s but is not one", desc)
		}
		return f, nil
	}
	if f, ok := formatByType(in.mime); ok {
		return f, nil
	}
	return sniffText(in.data), nil
}

func chosenFormat(format string, zr *zip.Reader) (string, error) {
	desc, isZipFormat := zipFormats[format]
	switch {
	case !isKnownFormat(format):
		return "", fmt.Errorf("format %q is not one of %s", format, strings.Join(fileFormats, ", "))
	case isZipFormat && zr == nil:
		return "", fmt.Errorf("it is not %s", desc)
	}
	return format, nil
}

func isKnownFormat(f string) bool {
	for _, k := range fileFormats {
		if k == f {
			return true
		}
	}
	return false
}

// zipFormat names the document a zip holds by the entries that define it.
func zipFormat(zr *zip.Reader) (string, error) {
	for _, f := range zr.File {
		switch f.Name {
		case "xl/workbook.xml":
			return "xlsx", nil
		case "word/document.xml":
			return "docx", nil
		case "mimetype":
			if zipEntryHas(f, "opendocument.spreadsheet") {
				return "ods", nil
			}
		}
	}
	return "", errors.New("it is a zip archive, not an Excel, OpenDocument sheet or Word file")
}

func zipEntryHas(f *zip.File, s string) bool {
	rc, err := f.Open()
	if err != nil {
		return false
	}
	defer func() { _ = rc.Close() }()
	b, _ := io.ReadAll(io.LimitReader(rc, 256))
	return strings.Contains(string(b), s)
}

func formatByName(name string) (string, bool) {
	switch strings.ToLower(path.Ext(name)) {
	case ".xlsx", ".xlsm":
		return "xlsx", true
	case ".ods":
		return "ods", true
	case ".docx":
		return "docx", true
	case ".csv":
		return "csv", true
	case ".tsv", ".tab":
		return "tsv", true
	case ".json":
		return "json", true
	case ".ndjson", ".jsonl":
		return "ndjson", true
	case ".xml":
		return "xml", true
	case ".txt", ".log", ".md":
		return "text", true
	}
	return "", false
}

func formatByType(mime string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(strings.Split(mime, ";")[0])) {
	case "text/csv":
		return "csv", true
	case "text/tab-separated-values":
		return "tsv", true
	case "application/json":
		return "json", true
	case "application/x-ndjson":
		return "ndjson", true
	}
	return "", false
}

// sniffText tells JSON, JSON lines and XML from plain text by their first
// characters. CSV is never guessed: text with commas is still text.
func sniffText(data []byte) string {
	s := bytes.TrimSpace(bytes.TrimPrefix(data, utf8BOM))
	switch {
	case len(s) == 0:
		return "text"
	case s[0] == '{' || s[0] == '[':
		if json.Valid(s) {
			return "json"
		}
		return "ndjson"
	case s[0] == '<':
		return "xml"
	}
	return "text"
}

// openZip opens a zip-based file, refusing one whose entries would inflate
// past the limit before anything inflates them. archive/zip refuses an
// entry that inflates past its declared size, so the declared sizes hold.
func openZip(data []byte, spec readFileSpec) (*zip.Reader, error) {
	if !isZip(data) {
		return nil, nil
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("it is not a readable zip: %w", err)
	}
	limit := min(uint64(spec.maxBytes)*zipInflation, maxInflatedBytes)
	var total uint64
	for _, f := range zr.File {
		total += f.UncompressedSize64
	}
	if total > limit {
		return nil, fmt.Errorf("it inflates to %d bytes, above the %d allowed", total, limit)
	}
	return zr, nil
}
