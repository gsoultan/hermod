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
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"path"
	"strconv"
	"strings"
	"time"
)

// maxXLSXColumns is Excel's own last column, XFD.
const maxXLSXColumns = 16_384

// readXLSX reads one sheet of a workbook as a stream. The sheet is decoded
// element by element and each row handed to the table builder as it ends,
// so memory holds the shared strings and the rows read, never the workbook's
// object model; reading stops at the row limit.
func readXLSX(zr *zip.Reader, spec readFileSpec) (any, error) {
	wb, err := openWorkbook(zr, spec.sheet)
	if err != nil {
		return nil, err
	}
	f, err := zr.Open(wb.sheetPath)
	if err != nil {
		return nil, fmt.Errorf("the workbook has no %s", wb.sheetPath)
	}
	defer func() { _ = f.Close() }()
	s := &xlsxSheetReader{wb: wb, spec: spec, b: newTableBuilder(spec)}
	if err := s.read(f); err != nil {
		return nil, err
	}
	return s.b.out, nil
}

// xlsxBook is what reading a sheet needs from the rest of the workbook.
type xlsxBook struct {
	sheetPath string
	strings   []any  // boxed once, so a cell that uses one allocates nothing
	dateStyle []bool // by style index: the cell's number format is a date
	date1904  bool
}

func openWorkbook(zr *zip.Reader, sheet string) (*xlsxBook, error) {
	wb := &xlsxBook{}
	target, err := sheetTarget(zr, sheet, wb)
	if err != nil {
		return nil, err
	}
	wb.sheetPath = target
	if wb.strings, err = sharedStrings(zr); err != nil {
		return nil, err
	}
	if wb.dateStyle, err = dateStyles(zr); err != nil {
		return nil, err
	}
	return wb, nil
}

// sheetTarget finds the sheet's part: its relationship id in workbook.xml,
// then that id's target in the workbook's relationships.
func sheetTarget(zr *zip.Reader, want string, wb *xlsxBook) (string, error) {
	var book struct {
		Pr struct {
			Date1904 string `xml:"date1904,attr"`
		} `xml:"workbookPr"`
		Sheets []struct {
			Name string     `xml:"name,attr"`
			Attr []xml.Attr `xml:",any,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := decodeZipXML(zr, "xl/workbook.xml", &book); err != nil {
		return "", err
	}
	wb.date1904 = book.Pr.Date1904 == "1" || book.Pr.Date1904 == "true"
	rid := ""
	for _, s := range book.Sheets {
		if want == "" || s.Name == want {
			rid = relID(s.Attr)
			break
		}
	}
	switch {
	case rid == "" && want != "":
		return "", fmt.Errorf("it has no sheet %q", want)
	case rid == "":
		return "", errors.New("the workbook has no sheets")
	}
	var rels struct {
		Rel []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := decodeZipXML(zr, "xl/_rels/workbook.xml.rels", &rels); err != nil {
		return "", err
	}
	for _, r := range rels.Rel {
		if r.ID == rid {
			return partPath(r.Target), nil
		}
	}
	return "", errors.New("the workbook does not say where its sheet is")
}

func relID(attrs []xml.Attr) string {
	for _, a := range attrs {
		if a.Name.Local == "id" {
			return a.Value
		}
	}
	return ""
}

// partPath resolves a relationship target against xl/.
func partPath(target string) string {
	if strings.HasPrefix(target, "/") {
		return strings.TrimPrefix(path.Clean(target), "/")
	}
	return path.Clean(path.Join("xl", target))
}

// decodeZipXML decodes one part. encoding/xml expands no entity a document
// defines and fetches nothing, so a DOCTYPE in a workbook part is inert.
func decodeZipXML(zr *zip.Reader, name string, v any) error {
	f, err := zr.Open(name)
	if err != nil {
		return fmt.Errorf("the workbook has no %s", name)
	}
	defer func() { _ = f.Close() }()
	d := xml.NewDecoder(f)
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("the workbook's %s could not be read: %w", name, err)
	}
	return nil
}

// sharedStrings reads the workbook's string table, if it has one, with the
// sheet's scanner: a workbook of distinct values has as many strings as
// cells. Phonetic runs (rPh) are not part of the text.
func sharedStrings(zr *zip.Reader) ([]any, error) {
	f, err := zr.Open("xl/sharedStrings.xml")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("the workbook's strings could not be read: %w", err)
	}
	defer func() { _ = f.Close() }()
	r := &sstReader{}
	if err := scanTags(f, &r.inT, &r.cur, r.tag); err != nil {
		return nil, fmt.Errorf("the workbook's strings could not be read: %w", err)
	}
	return r.out, nil
}

// sstReader collects the string table's entries.
type sstReader struct {
	out             []any
	cur             []byte
	inT, inPhonetic bool
}

func (r *sstReader) tag(tag []byte) (bool, error) {
	end := tag[0] == '/'
	open := !end && tag[len(tag)-1] != '/'
	name := tag
	if end {
		name = tag[1:]
	}
	switch string(localName(name)) {
	case "si":
		if !end {
			r.cur = r.cur[:0]
			return false, nil
		}
		v, err := xmlText(r.cur)
		r.out = append(r.out, v)
		return false, err
	case "t":
		r.inT = open && !r.inPhonetic
	case "rPh":
		r.inPhonetic = open
	}
	return false, nil
}

// scanTags reads an XML part tag by tag, in place, calling handle with each
// tag between its angle brackets. While *keep is set the text between tags
// is appended to *text. Declarations and comments are skipped; a DOCTYPE is
// refused. handle returning done stops the scan.
func scanTags(r io.Reader, keep *bool, text *[]byte, handle func(tag []byte) (done bool, err error)) error {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		if err := readUntil(br, '<', *keep, text); err != nil {
			return eofIsEnd(err)
		}
		tag, err := br.ReadSlice('>')
		if err != nil {
			return eofIsEnd(err)
		}
		tag = tag[:len(tag)-1]
		if len(tag) == 0 || tag[0] == '?' {
			continue
		}
		if tag[0] == '!' {
			if bytes.HasPrefix(tag, []byte("!DOCTYPE")) {
				return errors.New("a DOCTYPE, which is refused")
			}
			continue
		}
		if done, err := handle(tag); done || err != nil {
			return err
		}
	}
}

func eofIsEnd(err error) error {
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

// dateStyles marks the cell styles whose number format shows a date or
// time: Excel stores a date as a number and only its style says otherwise.
func dateStyles(zr *zip.Reader) ([]bool, error) {
	var styles struct {
		NumFmts []struct {
			ID   int    `xml:"numFmtId,attr"`
			Code string `xml:"formatCode,attr"`
		} `xml:"numFmts>numFmt"`
		Xfs []struct {
			NumFmt int `xml:"numFmtId,attr"`
		} `xml:"cellXfs>xf"`
	}
	if _, err := fs.Stat(zr, "xl/styles.xml"); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err := decodeZipXML(zr, "xl/styles.xml", &styles); err != nil {
		return nil, err
	}
	custom := make(map[int]bool, len(styles.NumFmts))
	for _, f := range styles.NumFmts {
		custom[f.ID] = isDateFormat(f.Code)
	}
	out := make([]bool, len(styles.Xfs))
	for i, xf := range styles.Xfs {
		isDate, ok := custom[xf.NumFmt]
		out[i] = isDate || (!ok && builtinDateFormat(xf.NumFmt))
	}
	return out, nil
}

// builtinDateFormat is Excel's built-in date and time formats.
func builtinDateFormat(id int) bool {
	return (id >= 14 && id <= 22) || (id >= 27 && id <= 36) || (id >= 45 && id <= 47) || (id >= 50 && id <= 58)
}

// isDateFormat reads a custom number format as a date when, outside quoted
// text and [bracketed] sections, it has a day, month, year, hour or second.
func isDateFormat(code string) bool {
	quoted, bracket := false, false
	for i := 0; i < len(code); i++ {
		c := code[i]
		switch {
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '\\':
			i++
		case c == '[':
			bracket = true
		case c == ']':
			bracket = false
		case bracket:
		case strings.IndexByte("dmyhsDMYHS", c) >= 0:
			return true
		}
	}
	return false
}

// xlsxSheetReader reads a sheet part's rows with a scanner of its own
// rather than encoding/xml: a sheet is the bulk of a workbook, and the
// decoder allocates for every element and attribute. The scanner reads tags
// in place from a buffered reader and keeps one value buffer, so a cell costs
// only its value.
type xlsxSheetReader struct {
	wb   *xlsxBook
	spec readFileSpec
	b    *tableBuilder
	row  []any
	next int // the next row number, counted from 1

	col     int  // the cell's column, from 0
	kind    byte // the cell's t attribute: 's', 'b', 'e', 'i' (inlineStr), 't' (str), 'd' or 0
	style   int
	inCell  bool
	inValue bool
	value   []byte
}

func (s *xlsxSheetReader) read(r io.Reader) error {
	s.next = 1
	if err := scanTags(r, &s.inValue, &s.value, s.tag); err != nil {
		return fmt.Errorf("the sheet could not be read: %w", err)
	}
	return nil
}

// readUntil reads up to and including delim, appending what precedes it to
// *keep when keep is set, so a value longer than the buffer still arrives
// whole.
func readUntil(br *bufio.Reader, delim byte, keep bool, into *[]byte) error {
	for {
		chunk, err := br.ReadSlice(delim)
		body := chunk
		if err == nil {
			body = chunk[:len(chunk)-1]
		}
		if keep {
			if len(*into)+len(body) > maxCellText {
				return fmt.Errorf("a cell holds more than %d bytes of text", maxCellText)
			}
			*into = append(*into, body...)
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return err
		}
	}
}

// tag handles one tag, given without its angle brackets. done is the end of
// the sheet's data, after which nothing is read.
func (s *xlsxSheetReader) tag(tag []byte) (done bool, err error) {
	if tag[0] == '/' {
		return s.endTag(localName(tag[1:]))
	}
	name := localName(tag)
	selfClosing := tag[len(tag)-1] == '/'
	switch string(name) {
	case "row":
		err = s.startRow(tag)
		if selfClosing && err == nil {
			_, err = s.endTag([]byte("row"))
		}
	case "c":
		err = s.startCell(tag)
		if selfClosing && err == nil {
			_, err = s.endTag([]byte("c"))
		}
	case "v", "t":
		s.inValue = s.inCell && !selfClosing
	case "rPh":
		s.inValue = false
	}
	return false, err
}

func (s *xlsxSheetReader) endTag(name []byte) (bool, error) {
	switch string(name) {
	case "v", "t":
		s.inValue = false
	case "c":
		s.inCell, s.inValue = false, false
		v, err := s.cellValue()
		if err != nil || v == nil {
			return false, err
		}
		for len(s.row) < s.col {
			s.row = append(s.row, nil)
		}
		s.row = append(s.row, v)
	case "row":
		s.next++
		return false, s.b.add(s.row)
	case "sheetData":
		return true, nil
	}
	return false, nil
}

// localName is a tag's name without its namespace prefix.
func localName(tag []byte) []byte {
	end := bytes.IndexAny(tag, " \t\r\n/")
	if end < 0 {
		end = len(tag)
	}
	name := tag[:end]
	if i := bytes.IndexByte(name, ':'); i >= 0 {
		name = name[i+1:]
	}
	return name
}

// tagAttr is an attribute's raw value in a tag, read in place.
func tagAttr(tag []byte, name string) []byte {
	for i := 0; ; {
		j := bytes.Index(tag[i:], []byte(name))
		if j < 0 {
			return nil
		}
		j += i
		k := j + len(name)
		if j > 0 && isXMLSpace(tag[j-1]) && k+1 < len(tag) && tag[k] == '=' && (tag[k+1] == '"' || tag[k+1] == '\'') {
			q := tag[k+1]
			v := tag[k+2:]
			if end := bytes.IndexByte(v, q); end >= 0 {
				return v[:end]
			}
			return nil
		}
		i = k
	}
}

func isXMLSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }

// atoi reads a non-negative decimal without allocating; ok is false for
// anything else or a number past a million million.
func atoi(b []byte) (int, bool) {
	if len(b) == 0 || len(b) > 12 {
		return 0, false
	}
	n := 0
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

// startRow adds the rows a sheet skips, which are blank, before this one.
func (s *xlsxSheetReader) startRow(tag []byte) error {
	s.row = s.row[:0]
	n, ok := atoi(tagAttr(tag, "r"))
	if !ok || n < s.next {
		n = s.next
	}
	for ; s.next < n; s.next++ {
		if err := s.b.add(nil); err != nil {
			return err
		}
	}
	return nil
}

func (s *xlsxSheetReader) startCell(tag []byte) error {
	s.inCell = true
	s.value = s.value[:0]
	s.kind = 0
	if t := tagAttr(tag, "t"); len(t) > 0 {
		s.kind = t[0]
		if string(t) == "str" {
			s.kind = 't'
		}
	}
	s.style, _ = atoi(tagAttr(tag, "s"))
	s.col = len(s.row)
	if ref := tagAttr(tag, "r"); len(ref) > 0 {
		c, ok := columnIndex(ref)
		if !ok {
			return fmt.Errorf("a cell has the reference %q", ref)
		}
		s.col = max(c, len(s.row))
	}
	if s.col >= maxXLSXColumns {
		return fmt.Errorf("a row is wider than %d columns", maxXLSXColumns)
	}
	return nil
}

// cellValue is the cell's own type when typed cells are asked for: a
// number, a bool, a date as ISO 8601. As text, a number is the digits the
// file holds and a bool TRUE or FALSE. Empty and error cells are nil.
func (s *xlsxSheetReader) cellValue() (any, error) {
	raw := s.value
	switch s.kind {
	case 's':
		i, ok := atoi(raw)
		if !ok || i >= len(s.wb.strings) {
			return nil, nil
		}
		return s.wb.strings[i], nil
	case 'i', 't', 'd':
		return xmlText(raw)
	case 'e':
		return nil, nil
	case 'b':
		return xlsxBool(string(raw) == "1", s.spec.typed), nil
	}
	if len(raw) == 0 {
		return nil, nil
	}
	return s.number(raw), nil
}

func xlsxBool(v, typed bool) any {
	switch {
	case typed:
		return v
	case v:
		return "TRUE"
	}
	return "FALSE"
}

// xmlText is a value's text with its character references resolved; nil
// when empty.
func xmlText(raw []byte) (any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if bytes.IndexByte(raw, '&') < 0 {
		return string(raw), nil
	}
	var out string
	if err := xml.Unmarshal(append(append([]byte("<v>"), raw...), "</v>"...), &out); err != nil {
		return nil, fmt.Errorf("a cell's text could not be read: %w", err)
	}
	return out, nil
}

func (s *xlsxSheetReader) number(raw []byte) any {
	isDate := s.style < len(s.wb.dateStyle) && s.wb.dateStyle[s.style]
	if !s.spec.typed && !isDate {
		return string(raw)
	}
	f, ok := parseDecimal(raw)
	if !ok {
		var err error
		if f, err = strconv.ParseFloat(string(raw), 64); err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return string(raw)
		}
	}
	if isDate {
		return excelTime(f, s.wb.date1904)
	}
	return f
}

// pow10 are the powers of ten a float64 holds exactly.
var pow10 = [...]float64{1, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8, 1e9, 1e10, 1e11, 1e12, 1e13, 1e14, 1e15, 1e16, 1e17, 1e18, 1e19, 1e20, 1e21, 1e22}

// parseDecimal reads the plain decimals a sheet is mostly made of, such as
// 42, -7 or 1234.25, without allocating. It answers only where the answer is
// exact: at most 15 digits, so the digits are an exact integer and dividing
// by an exact power of ten rounds once, as strconv would. Anything else, an
// exponent included, is left to strconv.
func parseDecimal(b []byte) (float64, bool) {
	neg := len(b) > 0 && b[0] == '-'
	if neg {
		b = b[1:]
	}
	var mant uint64
	digits, frac, dot := 0, 0, false
	for _, c := range b {
		switch {
		case c == '.' && !dot:
			dot = true
		case c >= '0' && c <= '9':
			mant = mant*10 + uint64(c-'0')
			digits++
			if dot {
				frac++
			}
		default:
			return 0, false
		}
	}
	if digits == 0 || digits > 15 {
		return 0, false
	}
	f := float64(mant) / pow10[frac]
	if neg {
		f = -f
	}
	return f, true
}

// excelTime is a serial date as ISO 8601: a date alone when it has no time
// of day. Excel counts days from 1899-12-30 (its 1900 leap-year bug is in
// the serial numbers already), or from 1904-01-01.
func excelTime(serial float64, date1904 bool) string {
	epoch := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	if date1904 {
		epoch = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	serial = max(min(serial, 2_958_465), -693_594) // years 1 to 9999
	days := math.Floor(serial)
	ms := math.Round((serial - days) * 86_400_000)
	t := epoch.AddDate(0, 0, int(days)).Add(time.Duration(ms) * time.Millisecond)
	return isoTime(t)
}

// isoTime is a date alone when it has no time of day.
func isoTime(t time.Time) string {
	if t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0 && t.Nanosecond() == 0 {
		return t.Format(time.DateOnly)
	}
	return t.Format(time.RFC3339)
}

// columnIndex reads a cell reference's letters, "B7" being column 1.
func columnIndex(ref []byte) (int, bool) {
	n, i := 0, 0
	for ; i < len(ref) && ref[i] >= 'A' && ref[i] <= 'Z'; i++ {
		n = n*26 + int(ref[i]-'A'+1)
		if n > maxXLSXColumns {
			return maxXLSXColumns, true
		}
	}
	return n - 1, i > 0
}
