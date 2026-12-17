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
	"strings"
)

// readDOCX is the text of a Word document: its paragraphs, one per line,
// with tabs and line breaks kept. Tables are read as paragraphs; headers,
// footers and notes are not read. The document is decoded as a stream, and
// its text may be no longer than the file size limit.
func readDOCX(zr *zip.Reader, spec readFileSpec) (any, error) {
	body, err := zr.Open("word/document.xml")
	if err != nil {
		return nil, errors.New("it has no word/document.xml")
	}
	defer func() { _ = body.Close() }()
	d := xml.NewDecoder(body)
	r := &docxReader{limit: int(spec.maxBytes)}
	for {
		tok, err := d.RawToken()
		if errors.Is(err, io.EOF) {
			return r.text.String(), nil
		}
		if err != nil {
			return nil, fmt.Errorf("the document could not be read: %w", err)
		}
		if err := r.token(tok); err != nil {
			return nil, err
		}
	}
}

// docxReader collects a document's text, paragraph by paragraph.
type docxReader struct {
	text   strings.Builder
	paras  int
	inText bool
	limit  int
}

func (r *docxReader) token(tok xml.Token) error {
	switch tok := tok.(type) {
	case xml.Directive:
		return errors.New("the document has a DOCTYPE, which is refused")
	case xml.StartElement:
		r.start(tok.Name.Local)
	case xml.EndElement:
		r.inText = false
	case xml.CharData:
		if !r.inText {
			return nil
		}
		if r.text.Len()+len(tok) > r.limit {
			return fmt.Errorf("its text is longer than the %g MB this step reads", float64(r.limit)/(1<<20))
		}
		r.text.Write(tok)
	}
	return nil
}

func (r *docxReader) start(name string) {
	r.inText = name == "t"
	switch name {
	case "tab":
		r.text.WriteByte('\t')
	case "br", "cr":
		r.text.WriteByte('\n')
	case "p":
		if r.paras > 0 {
			r.text.WriteByte('\n')
		}
		r.paras++
	}
}
