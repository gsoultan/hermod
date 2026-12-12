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
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
)

// Upload limits used when a field sets none.
const (
	DefaultMaxUploadMB    = 5
	DefaultMaxUploadFiles = 1
)

// imageTypes are what an image field takes when it lists none.
var imageTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

// fileTypes are what a file field takes when it lists none.
var fileTypes = []string{"application/pdf", "image/png", "image/jpeg", "image/gif", "image/webp", "text/plain", "text/csv", "application/zip"}

// neverAccepted can carry script that runs when the file is opened in a
// browser, whatever a field lists.
var neverAccepted = []string{"text/html", "text/xml", "image/svg+xml", "application/xml", "application/javascript", "text/javascript"}

// Upload is one file as it arrives with a submission: its details, and its
// contents in base64. The name is the base name only, never a path.
type Upload struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Data   string `json:"data"`
}

func isUpload(t string) bool {
	t = strings.ToLower(t)
	return t == "image" || t == "file"
}

// checkUploads reads the files the form's upload fields ask for, judging each
// by its contents rather than its name or the type the browser claims: a
// script renamed .png is still a script. Files under any other name are
// ignored.
func checkUploads(fields []FormField, form *multipart.Form, answers map[string]any) error {
	for _, f := range fields {
		if f.Name == "" || !isUpload(f.Type) {
			continue
		}
		var headers []*multipart.FileHeader
		if form != nil {
			headers = form.File[f.Name]
		}
		if len(headers) == 0 {
			if f.Required {
				return answerErr(f, "attach a file")
			}
			continue
		}
		maxFiles := cmpOr(f.MaxFiles, DefaultMaxUploadFiles)
		if len(headers) > maxFiles {
			return answerErr(f, "attach at most %d files", maxFiles)
		}
		files := make([]Upload, 0, len(headers))
		for _, fh := range headers {
			up, err := readUpload(f, fh)
			if err != nil {
				return err
			}
			files = append(files, up)
		}
		answers[f.Name] = files
	}
	return nil
}

func readUpload(f FormField, fh *multipart.FileHeader) (Upload, error) {
	maxBytes := int64(cmpOr(f.MaxSizeMB, DefaultMaxUploadMB)) << 20
	if fh.Size > maxBytes {
		return Upload{}, answerErr(f, "each file must be %d MB or smaller", maxBytes>>20)
	}
	file, err := fh.Open()
	if err != nil {
		return Upload{}, answerErr(f, "the file could not be read")
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil || int64(len(data)) > maxBytes {
		return Upload{}, answerErr(f, "each file must be %d MB or smaller", maxBytes>>20)
	}
	kind := contentType(data)
	if !acceptedType(f, kind) {
		return Upload{}, answerErr(f, "this kind of file is not accepted here")
	}
	sum := sha256.Sum256(data)
	return Upload{
		Name:   safeFileName(fh.Filename),
		Type:   kind,
		Size:   int64(len(data)),
		SHA256: hex.EncodeToString(sum[:]),
		Data:   base64.StdEncoding.EncodeToString(data),
	}, nil
}

// contentType is the file's type from its first bytes, without parameters.
func contentType(data []byte) string {
	t := http.DetectContentType(data)
	if i := strings.IndexByte(t, ';'); i >= 0 {
		t = t[:i]
	}
	if t == "text/plain" && looksLikeMarkup(data) {
		return "text/html"
	}
	return strings.TrimSpace(t)
}

// looksLikeMarkup catches SVG and HTML that DetectContentType files as text:
// an SVG that opens with a comment, say.
func looksLikeMarkup(data []byte) bool {
	head := strings.ToLower(string(data[:min(len(data), 1024)]))
	return strings.Contains(head, "<svg") || strings.Contains(head, "<script") || strings.Contains(head, "<html")
}

func acceptedType(f FormField, kind string) bool {
	if slices.Contains(neverAccepted, kind) {
		return false
	}
	allowed := f.Accept
	if len(allowed) == 0 {
		allowed = fileTypes
		if strings.EqualFold(f.Type, "image") {
			allowed = imageTypes
		}
	}
	return slices.Contains(allowed, kind)
}

// safeFileName keeps the base name, without a path, control characters or
// anything over 200 bytes.
func safeFileName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if name == "." || name == "/" || name == "" {
		name = "file"
	}
	if len(name) > 200 {
		name = name[:200]
	}
	return name
}
