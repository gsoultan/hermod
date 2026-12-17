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
	"encoding/base64"
	"fmt"
	"strings"
	"unicode/utf8"
)

// fileInput is one file to read: its bytes, and what its sender called it.
type fileInput struct {
	name, mime string
	data       []byte
	// object is the upload object the file came from, when it came from one,
	// so its contents can be dropped once read.
	object map[string]any
}

func (in fileInput) label() string {
	if in.name != "" {
		return in.name
	}
	return "the file"
}

// fileInputs reads the files a field holds: a list of uploads, one upload,
// base64 or plain text, or bytes.
func fileInputs(v any, spec readFileSpec) ([]fileInput, error) {
	switch v := v.(type) {
	case nil:
		return nil, fmt.Errorf("the record has no field %q", spec.field)
	case []any:
		out := make([]fileInput, 0, len(v))
		for i, el := range v {
			in, err := oneInput(el, spec)
			if err != nil {
				return nil, fmt.Errorf("file %d: %w", i+1, err)
			}
			out = append(out, in)
		}
		return out, nil
	default:
		in, err := oneInput(v, spec)
		if err != nil {
			return nil, err
		}
		return []fileInput{in}, nil
	}
}

func oneInput(v any, spec readFileSpec) (fileInput, error) {
	switch v := v.(type) {
	case map[string]any:
		return uploadInput(v, spec)
	case string:
		data, err := stringBytes(v, spec)
		return fileInput{data: data}, err
	case []byte:
		if err := checkSize(int64(len(v)), "", spec); err != nil {
			return fileInput{}, err
		}
		return fileInput{data: v}, nil
	default:
		return fileInput{}, fmt.Errorf("it holds %T, not a file", v)
	}
}

func uploadInput(obj map[string]any, spec readFileSpec) (fileInput, error) {
	in := fileInput{object: obj}
	in.name, _ = obj["name"].(string)
	in.mime, _ = obj["type"].(string)
	encoded, ok := obj["data"].(string)
	if !ok {
		return in, fmt.Errorf("%s has no contents: no \"data\" in base64", in.label())
	}
	if err := checkSize(int64(base64.StdEncoding.DecodedLen(len(encoded))), in.name, spec); err != nil {
		return in, err
	}
	data, err := decodeBase64(encoded)
	if err != nil {
		return in, fmt.Errorf("%s: its data is not base64", in.label())
	}
	in.data = data
	return in, checkSize(int64(len(data)), in.name, spec)
}

// stringBytes reads a string as base64 (or a data: URL) when it decodes to a
// zip or to text, and otherwise as the text itself.
func stringBytes(s string, spec readFileSpec) ([]byte, error) {
	if _, payload, ok := strings.Cut(s, ";base64,"); ok && strings.HasPrefix(s, "data:") {
		s = payload
	}
	if err := checkSize(int64(len(s)), "", spec); err != nil {
		if err := checkSize(int64(base64.StdEncoding.DecodedLen(len(s))), "", spec); err != nil {
			return nil, err
		}
	}
	if data, err := decodeBase64(s); err == nil && len(data) > 0 && (isZip(data) || utf8.Valid(data)) {
		return data, checkSize(int64(len(data)), "", spec)
	}
	return []byte(s), checkSize(int64(len(s)), "", spec)
}

func decodeBase64(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if data, err := base64.StdEncoding.DecodeString(s); err == nil {
		return data, nil
	}
	return base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
}

func checkSize(n int64, name string, spec readFileSpec) error {
	if n <= spec.maxBytes {
		return nil
	}
	if name == "" {
		name = "the file"
	}
	return fmt.Errorf("%s is larger than the %g MB this step reads", name, float64(spec.maxBytes)/(1<<20))
}

func isZip(data []byte) bool { return bytes.HasPrefix(data, []byte("PK\x03\x04")) }
