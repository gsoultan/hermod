// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package panmail

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/template"
)

// fieldTemplates is a JSON object whose values are templates, parsed once when
// the sink is built.
//
// Each value is rendered on its own rather than the whole object being
// rendered and then parsed: a row value holding a quote would otherwise break
// the JSON around it, and that is a failure no retry recovers from.
type fieldTemplates struct {
	keys   []string
	values map[string]string
}

// parseFieldTemplates reads a JSON object of templates. A value that is not a
// string is kept as its JSON text, so {"count": 3} sends "3".
func parseFieldTemplates(what, raw string) (fieldTemplates, error) {
	if strings.TrimSpace(raw) == "" {
		return fieldTemplates{}, nil
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return fieldTemplates{}, fmt.Errorf("panmail sink: the %s must be a JSON object of strings: %w", what, err)
	}
	out := fieldTemplates{values: make(map[string]string, len(decoded))}
	for key, value := range decoded {
		text, err := jsonText(value)
		if err != nil {
			return fieldTemplates{}, fmt.Errorf("panmail sink: the %s value %q: %w", what, key, err)
		}
		if err := checkTemplate(text); err != nil {
			return fieldTemplates{}, fmt.Errorf("panmail sink: the %s value %q is not a valid template: %w", what, key, err)
		}
		out.keys = append(out.keys, key)
		out.values[key] = text
	}
	slices.Sort(out.keys)
	return out, nil
}

// render renders every value against data. Nil when there are none.
func (f fieldTemplates) render(s *Sink, what string, data map[string]any) (map[string]string, error) {
	if len(f.keys) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(f.keys))
	for _, key := range f.keys {
		rendered, err := s.render(what+" "+key, f.values[key], data)
		if err != nil {
			return nil, err
		}
		out[key] = rendered
	}
	return out, nil
}

// jsonText is a JSON value as the string a push or a template receives.
func jsonText(value any) (string, error) {
	switch v := value.(type) {
	case string:
		return v, nil
	case nil:
		return "", nil
	default:
		encoded, err := json.Marshal(v)
		if err != nil {
			return "", err
		}
		return string(encoded), nil
	}
}

// checkTemplate refuses a template that does not parse, so a broken one is
// found at save rather than on every message.
func checkTemplate(tmpl string) error {
	if !templated(tmpl) {
		return nil
	}
	_, err := template.New("panmail").Parse(tmpl)
	return err
}

// checkTemplates is checkTemplate over several named fields.
func checkTemplates(fields map[string]string) error {
	var errs []error
	for name, tmpl := range fields {
		if err := checkTemplate(tmpl); err != nil {
			errs = append(errs, fmt.Errorf("panmail sink: the %s template is not valid: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

// foldWhitespace turns every run of whitespace into one space.
func foldWhitespace(s string) string { return strings.Join(strings.Fields(s), " ") }
