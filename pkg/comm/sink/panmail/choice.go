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
	"fmt"
	"strings"
)

// choice is a setting with a fixed set of values — a platform, a priority, a
// mode — that is either fixed when the sink is built or, written as a
// template, picked by each row. A fixed one is checked at New, so a typo is
// found at save; a templated one is checked per message, before anything is
// sent.
type choice[T any] struct {
	name  string
	tmpl  string // set when the value is a template
	value T
	parse func(string) (T, error)
}

// newChoice reads raw as a fixed value or, when it holds a template action,
// as a template that must at least parse.
func newChoice[T any](name, raw string, parse func(string) (T, error)) (choice[T], error) {
	c := choice[T]{name: name, parse: parse}
	if templated(raw) {
		if err := checkTemplate(raw); err != nil {
			return c, fmt.Errorf("panmail sink: the %s template is not valid: %w", name, err)
		}
		c.tmpl = raw
		return c, nil
	}
	v, err := parse(normalChoice(raw))
	if err != nil {
		return c, fmt.Errorf("panmail sink: %w", err)
	}
	c.value = v
	return c, nil
}

// resolve is the value for one message.
func (c choice[T]) resolve(s *Sink, data map[string]any) (T, error) {
	if c.tmpl == "" {
		return c.value, nil
	}
	rendered, err := s.render(c.name, c.tmpl, data)
	if err != nil {
		var zero T
		return zero, err
	}
	v, err := c.parse(normalChoice(rendered))
	if err != nil {
		return v, fmt.Errorf("panmail sink: for this message, %w", err)
	}
	return v, nil
}

// normalChoice trims a choice and reads a missing key as no choice at all.
func normalChoice(v string) string {
	v = strings.TrimSpace(v)
	if v == noValue {
		return ""
	}
	return v
}
