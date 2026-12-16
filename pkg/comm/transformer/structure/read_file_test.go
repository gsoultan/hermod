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
	"encoding/base64"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	xlsx "github.com/tealeg/xlsx"

	"github.com/gsoultan/hermod/pkg/comm/message"
)

// upload is a file as the form source delivers it.
func upload(name, typ string, data []byte) map[string]any {
	return map[string]any{
		"name": name, "type": typ, "size": len(data),
		"data": base64.StdEncoding.EncodeToString(data),
	}
}

func workbook(t *testing.T, sheets map[string][][]any) []byte {
	t.Helper()
	f := xlsx.NewFile()
	for _, name := range []string{"Prices", "Other"} {
		rows, ok := sheets[name]
		if !ok {
			continue
		}
		sh, err := f.AddSheet(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			row := sh.AddRow()
			for _, v := range r {
				c := row.AddCell()
				switch v := v.(type) {
				case nil:
				case string:
					c.SetString(v)
				case float64:
					c.SetFloat(v)
				case int:
					c.SetInt(v)
				case bool:
					c.SetBool(v)
				}
			}
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

const odsContent = `<?xml version="1.0" encoding="UTF-8"?>
<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0">
<office:body><office:spreadsheet>
<table:table table:name="Prices">
<table:table-row><table:table-cell office:value-type="string"><text:p>sku</text:p></table:table-cell><table:table-cell office:value-type="string"><text:p>price</text:p></table:table-cell><table:table-cell office:value-type="string"><text:p>active</text:p></table:table-cell></table:table-row>
<table:table-row><table:table-cell office:value-type="string"><text:p>A-1</text:p></table:table-cell><table:table-cell office:value-type="float" office:value="0.42"><text:p>0.42</text:p></table:table-cell><table:table-cell office:value-type="boolean" office:boolean-value="true"><text:p>TRUE</text:p></table:table-cell></table:table-row>
<table:table-row table:number-rows-repeated="3"><table:table-cell table:number-columns-repeated="3"/></table:table-row>
<table:table-row><table:table-cell table:number-columns-repeated="2" office:value-type="string"><text:p>B</text:p></table:table-cell><table:table-cell office:value-type="date" office:date-value="2026-12-01"><text:p>01/12/2026</text:p></table:table-cell></table:table-row>
</table:table>
</office:spreadsheet></office:body></office:document-content>`

func ods(t *testing.T) []byte {
	return zipOf(t, map[string]string{
		"mimetype":    "application/vnd.oasis.opendocument.spreadsheet",
		"content.xml": odsContent,
	})
}

func docx(t *testing.T) []byte {
	return zipOf(t, map[string]string{
		"[Content_Types].xml": `<Types/>`,
		"word/document.xml": `<?xml version="1.0"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` +
			`<w:p><w:r><w:t>Hello</w:t></w:r><w:r><w:tab/><w:t xml:space="preserve"> world</w:t></w:r></w:p>` +
			`<w:p><w:r><w:t>Second line</w:t></w:r></w:p></w:body></w:document>`,
	})
}

func TestReadFileFormats(t *testing.T) {
	prices := workbook(t, map[string][][]any{
		"Other":  {{"x"}, {"1"}},
		"Prices": {{"sku", "price", "active"}, {"A-1", 0.42, true}, {nil, nil, nil}, {"B-2", 7, false}},
	})
	tests := []struct {
		name  string
		value any
		cfg   map[string]any
		want  any
	}{
		{
			name:  "an excel upload, its sheet chosen by name, typed cells, empty rows skipped",
			value: []any{upload("prices.xlsx", "application/zip", prices)},
			cfg:   map[string]any{"sheet": "Prices"},
			want: []any{
				map[string]any{"sku": "A-1", "price": 0.42, "active": true},
				map[string]any{"sku": "B-2", "price": float64(7), "active": false},
			},
		},
		{
			name:  "excel cells as text",
			value: []any{upload("prices.xlsx", "application/zip", prices)},
			cfg:   map[string]any{"sheet": "Prices", "typedCells": false},
			want: []any{
				map[string]any{"sku": "A-1", "price": "0.42", "active": "TRUE"},
				map[string]any{"sku": "B-2", "price": "7", "active": "FALSE"},
			},
		},
		{
			name:  "excel without a header row gives lists of values",
			value: []any{upload("prices.xlsx", "application/zip", prices)},
			cfg:   map[string]any{"sheet": "Other", "headerRow": 0},
			want:  []any{[]any{"x"}, []any{"1"}},
		},
		{
			name:  "a renamed workbook is still read as one, by its contents",
			value: []any{upload("prices.csv", "application/zip", prices)},
			cfg:   map[string]any{"sheet": "Other"},
			want:  []any{map[string]any{"x": "1"}},
		},
		{
			name:  "an opendocument sheet, with repeated rows and columns",
			value: []any{upload("prices.ods", "application/zip", ods(t))},
			cfg:   map[string]any{},
			want: []any{
				map[string]any{"sku": "A-1", "price": 0.42, "active": true},
				map[string]any{"sku": "B", "price": "B", "active": "2026-12-01"},
			},
		},
		{
			name:  "csv by its name, header row, delimiter detected",
			value: []any{upload("people.csv", "text/plain", []byte("id;name\n1;Ada\n"))},
			cfg:   map[string]any{},
			want:  []any{map[string]any{"id": "1", "name": "Ada"}},
		},
		{
			name:  "tsv by its name",
			value: []any{upload("people.tsv", "text/plain", []byte("id\tname\n1\tAda\n"))},
			cfg:   map[string]any{},
			want:  []any{map[string]any{"id": "1", "name": "Ada"}},
		},
		{
			name:  "a utf-8 byte order mark does not reach the first column's name",
			value: []any{upload("people.csv", "text/csv", []byte("\xef\xbb\xbfid,name\n1,Ada\n"))},
			cfg:   map[string]any{},
			want:  []any{map[string]any{"id": "1", "name": "Ada"}},
		},
		{
			name:  "json by its contents",
			value: []any{upload("data", "text/plain", []byte(`[{"a":1}]`))},
			cfg:   map[string]any{},
			want:  []any{map[string]any{"a": float64(1)}},
		},
		{
			name:  "json lines",
			value: []any{upload("events.jsonl", "text/plain", []byte("{\"a\":1}\n\n{\"a\":2}\n"))},
			cfg:   map[string]any{},
			want:  []any{map[string]any{"a": float64(1)}, map[string]any{"a": float64(2)}},
		},
		{
			name:  "xml",
			value: []any{upload("a.xml", "text/plain", []byte(`<a><b>1</b></a>`))},
			cfg:   map[string]any{},
			want:  map[string]any{"a": map[string]any{"b": "1"}},
		},
		{
			name:  "plain text",
			value: []any{upload("notes.txt", "text/plain", []byte("hello\nworld"))},
			cfg:   map[string]any{},
			want:  "hello\nworld",
		},
		{
			name:  "a word document's text",
			value: []any{upload("letter.docx", "application/zip", docx(t))},
			cfg:   map[string]any{},
			want:  "Hello\t world\nSecond line",
		},
		{
			name:  "a single upload object, not a list",
			value: upload("people.csv", "text/csv", []byte("id\n1\n")),
			cfg:   map[string]any{},
			want:  []any{map[string]any{"id": "1"}},
		},
		{
			name:  "a bare base64 string",
			value: base64.StdEncoding.EncodeToString([]byte(`{"a":"b"}`)),
			cfg:   map[string]any{},
			want:  map[string]any{"a": "b"},
		},
		{
			name:  "text that is not base64 is read as it is",
			value: "id,name\n1,Ada",
			cfg:   map[string]any{"format": "csv"},
			want:  []any{map[string]any{"id": "1", "name": "Ada"}},
		},
		{
			name:  "bytes",
			value: []byte("id,name\n1,Ada"),
			cfg:   map[string]any{"format": "csv"},
			want:  []any{map[string]any{"id": "1", "name": "Ada"}},
		},
		{
			name:  "a format chosen by hand wins over the name",
			value: []any{upload("data.txt", "text/plain", []byte("a|b\n1|2"))},
			cfg:   map[string]any{"format": "csv", "delimiter": "|"},
			want:  []any{map[string]any{"a": "1", "b": "2"}},
		},
		{
			name:  "a header cell left empty gets a name of its own",
			value: []any{upload("x.csv", "text/csv", []byte("id,,id\n1,2,3"))},
			cfg:   map[string]any{},
			want:  []any{map[string]any{"id": "1", "column_2": "2", "id_3": "3"}},
		},
		{
			name:  "the header on a later row",
			value: []any{upload("x.csv", "text/csv", []byte("Report\nid,name\n1,Ada"))},
			cfg:   map[string]any{"headerRow": 2},
			want:  []any{map[string]any{"id": "1", "name": "Ada"}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := map[string]any{"field": "upload"}
			for k, v := range tc.cfg {
				cfg[k] = v
			}
			out, err := run(t, "read_file", newMsg(t, map[string]any{"upload": tc.value}), cfg)
			if err != nil {
				t.Fatalf("read_file: %v", err)
			}
			if got := out.Data()["rows"]; !reflect.DeepEqual(got, tc.want) {
				t.Errorf("rows = %#v\nwant   %#v", got, tc.want)
			}
		})
	}
}

func TestReadFileEveryFileTagsRowsWithTheirFile(t *testing.T) {
	files := []any{
		upload("a.csv", "text/csv", []byte("id\n1\n")),
		upload("b.csv", "text/csv", []byte("id\n2\n")),
	}
	out, err := run(t, "read_file", newMsg(t, map[string]any{"up": files}),
		map[string]any{"field": "up", "files": "all", "targetField": "lines"})
	if err != nil {
		t.Fatal(err)
	}
	want := []any{
		map[string]any{"id": "1", "_file": "a.csv"},
		map[string]any{"id": "2", "_file": "b.csv"},
	}
	if got := out.Data()["lines"]; !reflect.DeepEqual(got, want) {
		t.Errorf("lines = %#v, want %#v", got, want)
	}
}

// The first file only, unless every file is asked for: a field that takes
// three files used to be read as if it held one.
func TestReadFileFirstFileByDefault(t *testing.T) {
	files := []any{
		upload("a.csv", "text/csv", []byte("id\n1\n")),
		upload("b.csv", "text/csv", []byte("id\n2\n")),
	}
	out, err := run(t, "read_file", newMsg(t, map[string]any{"up": files}), map[string]any{"field": "up"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := out.Data()["rows"], []any{map[string]any{"id": "1"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("rows = %#v, want %#v", got, want)
	}
}

// The base64 is the bulk of a submission; it is dropped once read, unless
// asked to stay, and the file's other details are kept.
func TestReadFileDropsTheContentsOnceRead(t *testing.T) {
	msg := newMsg(t, map[string]any{"up": []any{upload("a.csv", "text/csv", []byte("id\n1\n"))}})
	out, err := run(t, "read_file", msg, map[string]any{"field": "up"})
	if err != nil {
		t.Fatal(err)
	}
	file := out.Data()["up"].([]any)[0].(map[string]any)
	if _, ok := file["data"]; ok {
		t.Errorf("data is still there: %v", file)
	}
	if file["name"] != "a.csv" {
		t.Errorf("name = %v, want it kept", file["name"])
	}

	msg = newMsg(t, map[string]any{"up": []any{upload("a.csv", "text/csv", []byte("id\n1\n"))}})
	out, err = run(t, "read_file", msg, map[string]any{"field": "up", "dropContents": false})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := out.Data()["up"].([]any)[0].(map[string]any)["data"]; !ok {
		t.Error("data was dropped although dropContents is off")
	}
}

func TestReadFileEmptyFieldPassesTheRecordThrough(t *testing.T) {
	out, err := run(t, "read_file", newMsg(t, map[string]any{"up": []any{}, "id": 1}), map[string]any{"field": "up"})
	if err != nil {
		t.Fatalf("an optional upload left empty failed the record: %v", err)
	}
	if got := out.Data()["rows"]; !reflect.DeepEqual(got, []any{}) {
		t.Errorf("rows = %#v, want an empty list", got)
	}
}

func TestReadFileRefuses(t *testing.T) {
	big := workbook(t, map[string][][]any{"Prices": {{"a"}, {"1"}, {"2"}, {"3"}}})
	bomb := zipOf(t, map[string]string{"xl/workbook.xml": strings.Repeat("a", 3<<20)})
	tests := []struct {
		name    string
		value   any
		cfg     map[string]any
		wantErr string
	}{
		{"no field chosen", nil, map[string]any{"field": ""}, "choose the field"},
		{"a missing field", nil, map[string]any{}, "no field"},
		{"a value that is not a file", 42, map[string]any{}, "not a file"},
		{"a pdf", []any{upload("scan.pdf", "application/pdf", []byte("%PDF-1.7\n..."))}, map[string]any{}, "PDF"},
		{"an old excel file", []any{upload("old.xls", "application/octet-stream", []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1rest"))}, map[string]any{}, ".xls"},
		{"a zip that is no document", []any{upload("a.zip", "application/zip", zipOf(t, map[string]string{"a.txt": "x"}))}, map[string]any{}, "zip"},
		{"a file named .xlsx that is not a workbook", []any{upload("a.xlsx", "text/plain", []byte("hello"))}, map[string]any{}, "Excel"},
		{"a missing sheet", []any{upload("a.xlsx", "application/zip", big)}, map[string]any{"sheet": "Nope"}, "Nope"},
		{"more rows than allowed", []any{upload("a.xlsx", "application/zip", big)}, map[string]any{"maxRows": 2}, "2 rows"},
		{"a csv with more rows than allowed", []any{upload("a.csv", "text/csv", []byte("a\n1\n2\n3\n"))}, map[string]any{"maxRows": 2}, "2 rows"},
		{"a file over the size limit", []any{upload("a.txt", "text/plain", bytes.Repeat([]byte("a"), 2<<20))}, map[string]any{"maxSizeMB": 1}, "1 MB"},
		{"a zip bomb", []any{upload("a.xlsx", "application/zip", bomb)}, map[string]any{"maxSizeMB": 0.2}, "inflates"},
		{"an unknown format", []any{upload("a.txt", "text/plain", []byte("x"))}, map[string]any{"format": "yaml"}, "yaml"},
		{"malformed json", []any{upload("a.json", "text/plain", []byte(`{"a":`))}, map[string]any{}, "json"},
		{"an xml document type", []any{upload("a.xml", "text/plain", []byte(`<!DOCTYPE a [<!ENTITY b "c">]><a/>`))}, map[string]any{}, "DOCTYPE"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fields := map[string]any{}
			if tc.value != nil {
				fields["upload"] = tc.value
			}
			cfg := map[string]any{"field": "upload"}
			for k, v := range tc.cfg {
				cfg[k] = v
			}
			_, err := run(t, "read_file", newMsg(t, fields), cfg)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want one mentioning %q", err, tc.wantErr)
			}
		})
	}
}

// LibreOffice ends a sheet with one empty row repeated to the sheet's last
// row, and each row with one empty cell repeated to the last column. Built
// out, that is a million rows of sixteen thousand cells.
func TestReadFileODSTrailingRepeatsCostNothing(t *testing.T) {
	content := strings.Replace(odsContent, "</table:table>",
		`<table:table-row table:number-rows-repeated="1048570"><table:table-cell table:number-columns-repeated="16384"/></table:table-row></table:table>`, 1)
	content = strings.Replace(content, `<text:p>active</text:p></table:table-cell>`,
		`<text:p>active</text:p></table:table-cell><table:table-cell table:number-columns-repeated="16381"/>`, 1)
	file := zipOf(t, map[string]string{
		"mimetype":    "application/vnd.oasis.opendocument.spreadsheet",
		"content.xml": content,
	})
	out, err := run(t, "read_file", newMsg(t, map[string]any{"up": []any{upload("p.ods", "", file)}}),
		map[string]any{"field": "up", "maxRows": 10})
	if err != nil {
		t.Fatalf("read_file: %v", err)
	}
	if rows := out.Data()["rows"].([]any); len(rows) != 2 {
		t.Errorf("got %d rows, want the 2 that hold values", len(rows))
	}
}

func TestReadFileBoundsWhatAFileCanCost(t *testing.T) {
	pastLastColumn := zipOf(t, map[string]string{
		"xl/workbook.xml":            `<workbook><sheets><sheet name="S" r:id="rId1" xmlns:r="r"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":   `<worksheet><sheetData><row r="1"><c r="XFE1"><v>1</v></c></row></sheetData></worksheet>`,
	})
	wide := strings.Replace(odsContent, "</table:table>",
		`<table:table-row table:number-rows-repeated="1000"><table:table-cell table:number-columns-repeated="16384" office:value-type="string"><text:p>x</text:p></table:table-cell></table:table-row></table:table>`, 1)
	wideODS := zipOf(t, map[string]string{"mimetype": "application/vnd.oasis.opendocument.spreadsheet", "content.xml": wide})
	longDoc := zipOf(t, map[string]string{"word/document.xml": `<w:document xmlns:w="w"><w:body><w:p><w:r><w:t>` +
		strings.Repeat("a", 4096) + `</w:t></w:r></w:p></w:body></w:document>`})
	tests := []struct {
		name    string
		file    map[string]any
		cfg     map[string]any
		wantErr string
	}{
		{"a cell past Excel's last column, which would be a row of filler", upload("a.xlsx", "", pastLastColumn), nil, "columns"},
		{"an opendocument row repeated wide and long", upload("a.ods", "", wideODS), map[string]any{"maxRows": 5000}, "cells"},
		{"a word document whose text outgrows the size limit", upload("a.docx", "", longDoc), map[string]any{"maxSizeMB": 0.002}, "text is longer"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := map[string]any{"field": "up"}
			for k, v := range tc.cfg {
				cfg[k] = v
			}
			_, err := run(t, "read_file", newMsg(t, map[string]any{"up": []any{tc.file}}), cfg)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want one mentioning %q", err, tc.wantErr)
			}
		})
	}
}

func csvFile(rows int) []byte {
	var b bytes.Buffer
	b.WriteString("sku,name,price,qty\n")
	for i := range rows {
		fmt.Fprintf(&b, "A-%d,Steel bolt %d,%d.25,%d\n", i, i, i, i%7)
	}
	return b.Bytes()
}

// What reading costs beyond its result. A row of four columns is one map;
// each cell is the value in it. Nothing else may be allocated per row: the
// reader's record and row buffer are reused, and the header names are shared.
func TestReadFileAllocatesOnlyItsResult(t *testing.T) {
	const rows = 2000
	data := csvFile(rows)
	tr := &ReadFile{}
	cfg := map[string]any{"field": "up", "format": "csv", "dropContents": false}
	msg := newMsg(t, map[string]any{"up": data})
	allocs := testing.AllocsPerRun(5, func() {
		if _, err := tr.Transform(t.Context(), msg, cfg); err != nil {
			t.Fatal(err)
		}
	})
	// Per row: the line the CSV reader reads, the row's map, and its four
	// cells boxed as values. A fixed amount beyond that, for the result list
	// growing and the reader itself.
	if limit := float64(rows*7 + 64); allocs > limit {
		t.Errorf("%.0f allocations for %d rows, want at most %.0f: the line, the map and its cells", allocs, rows, limit)
	}
}

func BenchmarkReadFileCSV(b *testing.B) {
	data := csvFile(10_000)
	encoded := base64.StdEncoding.EncodeToString(data)
	tr := &ReadFile{}
	cfg := map[string]any{"field": "up", "dropContents": false}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		msg := message.AcquireMessage()
		msg.SetData("up", []any{map[string]any{"name": "a.csv", "type": "text/csv", "data": encoded}})
		if _, err := tr.Transform(b.Context(), msg, cfg); err != nil {
			b.Fatal(err)
		}
		msg.Release()
	}
}

func BenchmarkReadFileXLSX(b *testing.B) {
	rows := [][]any{{"sku", "name", "price", "qty"}}
	for i := range 10_000 {
		rows = append(rows, []any{fmt.Sprintf("A-%d", i), "Steel bolt", float64(i) + 0.25, i % 7})
	}
	t := &testing.T{}
	data := workbook(t, map[string][][]any{"Prices": rows})
	encoded := base64.StdEncoding.EncodeToString(data)
	tr := &ReadFile{}
	cfg := map[string]any{"field": "up", "dropContents": false}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		msg := message.AcquireMessage()
		msg.SetData("up", []any{map[string]any{"name": "a.xlsx", "data": encoded}})
		if _, err := tr.Transform(b.Context(), msg, cfg); err != nil {
			b.Fatal(err)
		}
		msg.Release()
	}
}

// A workbook as Excel itself writes one, rather than as the test library
// does: dates as styled numbers, a 1904 date system, inline and formula
// strings, escaped text, a phonetic run, skipped rows and cells, a namespace
// prefix.
func TestReadFileExcelAsExcelWritesIt(t *testing.T) {
	file := zipOf(t, map[string]string{
		"xl/workbook.xml": `<?xml version="1.0"?><x:workbook xmlns:x="m" xmlns:r="r"><x:workbookPr date1904="1"/>` +
			`<x:sheets><x:sheet name="First" r:id="rId9"/><x:sheet name="Data" sheetId="2" r:id="rId2"/></x:sheets></x:workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId2" Target="/xl/worksheets/data.xml"/>` +
			`<Relationship Id="rId9" Target="worksheets/first.xml"/></Relationships>`,
		"xl/sharedStrings.xml": `<sst><si><t>name</t></si><si><r><t>A &amp; </t></r><r><t>B</t></r><rPh><t>ignored</t></rPh></si><si><t/></si><si><t>when</t></si></sst>`,
		"xl/styles.xml": `<styleSheet><numFmts><numFmt numFmtId="164" formatCode="&quot;day&quot;\ yyyy-mm-dd"/><numFmt numFmtId="165" formatCode="0.00&quot;h&quot;"/></numFmts>` +
			`<cellXfs><xf numFmtId="0"/><xf numFmtId="164"/><xf numFmtId="14"/><xf numFmtId="165"/></cellXfs></styleSheet>`,
		"xl/worksheets/data.xml": `<x:worksheet xmlns:x="m"><x:sheetData>` +
			`<x:row r="1"><x:c r="A1" t="s"><x:v>0</x:v></x:c><x:c r="C1" t="s"><x:v>3</x:v></x:c><x:c r="D1" t="inlineStr"><x:is><x:t>cost</x:t></x:is></x:c></x:row>` +
			`<x:row r="3"><x:c r="A3" t="s"><x:v>1</x:v></x:c><x:c r="C3" s="1"><x:v>0</x:v></x:c><x:c r="D3" s="3"><x:v>1.50</x:v></x:c></x:row>` +
			`<x:row r="4"><x:c r="A4" t="str"><x:f>A1</x:f><x:v>&lt;b&gt;</x:v></x:c><x:c r="B4" t="e"><x:v>#N/A</x:v></x:c><x:c r="C4" s="2"><x:v>1.5</x:v></x:c><x:c r="D4" t="b"><x:v>0</x:v></x:c></x:row>` +
			`</x:sheetData></x:worksheet>`,
		"xl/worksheets/first.xml": `<worksheet><sheetData/></worksheet>`,
	})
	out, err := run(t, "read_file", newMsg(t, map[string]any{"up": []any{upload("book.xlsx", "application/zip", file)}}),
		map[string]any{"field": "up", "sheet": "Data", "skipEmptyRows": false})
	if err != nil {
		t.Fatalf("read_file: %v", err)
	}
	want := []any{
		map[string]any{"name": nil, "column_2": nil, "when": nil, "cost": nil},
		map[string]any{"name": "A & B", "column_2": nil, "when": "1904-01-01", "cost": 1.5},
		map[string]any{"name": "<b>", "column_2": nil, "when": "1904-01-02T12:00:00Z", "cost": false},
	}
	if got := out.Data()["rows"]; !reflect.DeepEqual(got, want) {
		t.Errorf("rows = %#v\nwant   %#v", got, want)
	}
}

func TestParseDecimalMatchesStrconv(t *testing.T) {
	for _, s := range []string{"0", "-0", "42", "-7", "1234.25", "0.1", "0.42", "999999999999999", "123456789.123456", "1.", ".5", "1e5", "1234567890123456", "", "-", "1.2.3", "+1"} {
		got, ok := parseDecimal([]byte(s))
		want, err := strconv.ParseFloat(s, 64)
		if ok && (err != nil || got != want) {
			t.Errorf("parseDecimal(%q) = %v, strconv says %v (%v)", s, got, want, err)
		}
	}
}

func FuzzParseDecimal(f *testing.F) {
	for _, s := range []string{"0", "1234.25", "-0.001", "999999999999999"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got, ok := parseDecimal([]byte(s))
		if !ok {
			return
		}
		if want, err := strconv.ParseFloat(s, 64); err != nil || got != want {
			t.Fatalf("parseDecimal(%q) = %v, strconv says %v (%v)", s, got, want, err)
		}
	})
}

// No input may panic, whatever its bytes and whatever the node asks for:
// a panic in a transformer stops the workflow.
func FuzzReadFile(f *testing.F) {
	t := &testing.T{}
	for _, seed := range [][]byte{
		workbook(t, map[string][][]any{"Prices": {{"a", "b"}, {1.5, true}}}),
		ods(t), docx(t),
		[]byte("a,b\n1,2\n"), []byte(`[{"a":1}]`), []byte("{\"a\":1}\n{\"a\":2}"), []byte("<a><b>1</b></a>"), []byte("text"),
	} {
		for _, format := range []string{"auto", "csv", "xlsx"} {
			f.Add(seed, format, int64(1), false)
		}
	}
	formats := append([]string{"auto"}, fileFormats...)
	f.Fuzz(func(t *testing.T, data []byte, format string, header int64, all bool) {
		if !slices.Contains(formats, format) {
			format = formats[int(uint(len(format))%uint(len(formats)))]
		}
		files := "first"
		if all {
			files = "all"
		}
		cfg := map[string]any{"field": "up", "format": format, "headerRow": header % 4, "files": files, "maxRows": 500, "maxSizeMB": 1}
		msg := message.AcquireMessage()
		defer msg.Release()
		msg.SetData("up", []any{map[string]any{"name": "f", "data": base64.StdEncoding.EncodeToString(data)}, data})
		_, _ = (&ReadFile{}).Transform(t.Context(), msg, cfg)
	})
}
