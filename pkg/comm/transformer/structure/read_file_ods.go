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
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// maxODSColumns bounds a row's width, and maxCellText one cell's text.
const (
	maxODSColumns = 16_384
	maxCellText   = 1 << 20
)

// odsReader reads one table of an OpenDocument sheet's content.xml as a
// stream. LibreOffice ends a sheet with one empty row repeated to the last
// row, and a row with one empty cell repeated to the last column; runs of
// empty rows and cells are therefore counted, and built only when something
// follows them.
type odsReader struct {
	spec      readFileSpec
	b         *tableBuilder
	row       []any
	rowRepeat int
	blankRows int
	blankCell int
	cell      any // the typed value of the cell being read, if it has one
	cellCount int
	inCell    bool
	paras     int
	text      strings.Builder
	found     bool
	depth     int
}

func readODS(zr *zip.Reader, spec readFileSpec) (any, error) {
	content, err := zr.Open("content.xml")
	if err != nil {
		return nil, errors.New("it has no content.xml")
	}
	defer func() { _ = content.Close() }()
	r := &odsReader{spec: spec, b: newTableBuilder(spec)}
	if err := r.read(content); err != nil {
		return nil, err
	}
	return r.b.out, nil
}

func (r *odsReader) read(content io.Reader) error {
	d := xml.NewDecoder(content)
	for {
		tok, err := d.RawToken()
		if errors.Is(err, io.EOF) {
			return r.missing(r.found)
		}
		if err != nil {
			return fmt.Errorf("the sheet could not be read: %w", err)
		}
		if err := r.token(tok); err != nil {
			return err
		}
	}
}

// token handles one token. depth counts the elements open inside the table
// being read; outside it, only the table's own start matters.
func (r *odsReader) token(tok xml.Token) error {
	switch tok := tok.(type) {
	case xml.Directive:
		return errors.New("the sheet has a DOCTYPE, which is refused")
	case xml.StartElement:
		if r.depth > 0 {
			r.depth++
			r.start(tok)
		} else if tok.Name.Local == "table" && !r.found && r.wanted(tok) {
			r.found, r.depth = true, 1
		}
	case xml.EndElement:
		if r.depth == 0 {
			return nil
		}
		r.depth--
		return r.end(tok)
	case xml.CharData:
		return r.charData(tok)
	}
	return nil
}

func (r *odsReader) charData(tok xml.CharData) error {
	if r.depth == 0 || !r.inCell {
		return nil
	}
	if r.text.Len()+len(tok) > maxCellText {
		return fmt.Errorf("a cell holds more than %d bytes of text", maxCellText)
	}
	r.text.Write(tok)
	return nil
}

func (r *odsReader) missing(found bool) error {
	switch {
	case found:
		return nil
	case r.spec.sheet != "":
		return fmt.Errorf("it has no sheet %q", r.spec.sheet)
	}
	return errors.New("it has no sheets")
}

func (r *odsReader) wanted(tok xml.StartElement) bool {
	return r.spec.sheet == "" || attr(tok, "name") == r.spec.sheet
}

func (r *odsReader) start(tok xml.StartElement) {
	switch tok.Name.Local {
	case "table-row":
		r.row, r.blankCell = r.row[:0], 0
		r.rowRepeat = repeat(tok, "number-rows-repeated")
	case "table-cell", "covered-table-cell":
		r.inCell, r.paras = true, 0
		r.text.Reset()
		r.cell = odsTyped(tok, r.spec.typed)
		r.cellCount = repeat(tok, "number-columns-repeated")
	case "p":
		if r.inCell && r.paras > 0 {
			r.text.WriteByte('\n')
		}
		r.paras++
	case "s":
		for range min(repeat(tok, "c"), 1024) {
			r.text.WriteByte(' ')
		}
	case "tab":
		r.text.WriteByte('\t')
	case "line-break":
		r.text.WriteByte('\n')
	}
}

func (r *odsReader) end(tok xml.EndElement) error {
	switch tok.Name.Local {
	case "table-cell", "covered-table-cell":
		r.inCell = false
		return r.endCell()
	case "table-row":
		return r.endRow()
	}
	return nil
}

func (r *odsReader) endCell() error {
	v := r.cell
	if v == nil && r.text.Len() > 0 {
		v = r.text.String()
	}
	if v == nil {
		r.blankCell += r.cellCount
		return nil
	}
	if r.blankCell+r.cellCount > maxODSColumns-len(r.row) {
		return fmt.Errorf("a row is wider than %d columns", maxODSColumns)
	}
	r.row = append(r.row, make([]any, r.blankCell)...)
	for range r.cellCount {
		r.row = append(r.row, v)
	}
	r.blankCell = 0
	return nil
}

func (r *odsReader) endRow() error {
	if len(r.row) == 0 {
		// Bounded: a count, however large, costs nothing until a row
		// with values follows it, and then add refuses past maxRows.
		r.blankRows = min(r.blankRows+r.rowRepeat, maxFileRows+1)
		return nil
	}
	for range r.blankRows {
		if err := r.b.add(nil); err != nil {
			return err
		}
	}
	r.blankRows = 0
	for range min(r.rowRepeat, maxFileRows+1) {
		if err := r.b.add(r.row); err != nil {
			return err
		}
	}
	return nil
}

// odsTyped is a cell's value from its office: attributes, when typed cells
// are asked for and it has one: a number, a bool, or a date or time as
// written (ISO 8601). Text, and every cell when cells are text, is read from
// the cell's paragraphs instead.
func odsTyped(tok xml.StartElement, typed bool) any {
	if !typed {
		return nil
	}
	switch attr(tok, "value-type") {
	case "float", "percentage", "currency":
		if f, err := strconv.ParseFloat(attr(tok, "value"), 64); err == nil {
			return f
		}
	case "boolean":
		return attr(tok, "boolean-value") == "true"
	case "date":
		return nonEmpty(attr(tok, "date-value"))
	case "time":
		return nonEmpty(attr(tok, "time-value"))
	}
	return nil
}

func nonEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func attr(tok xml.StartElement, local string) string {
	for _, a := range tok.Attr {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// repeat reads a repeat count, at least 1.
func repeat(tok xml.StartElement, local string) int {
	n, err := strconv.Atoi(attr(tok, local))
	if err != nil || n < 1 {
		return 1
	}
	return n
}
