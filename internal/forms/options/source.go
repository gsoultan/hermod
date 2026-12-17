// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package options loads the choices of a form's choice field from an HTTP API
// or from a query on a saved database connection. Everything runs on the
// server: the form page and its visitors never see the address, the headers
// or the query, only the choices that came back.
package options

import (
	"errors"
	"fmt"
	"strings"
)

// Kinds of option source. Static is the default: the field's own list.
const (
	KindStatic   = "static"
	KindAPI      = "api"
	KindDatabase = "database"
)

// Limits on what one source may return and how long it is kept.
const (
	MaxOptions       = 1000
	MaxTextLength    = 500
	DefaultCacheTTL  = 300 // seconds
	MaxCacheTTL      = 86400
	maxResponseBytes = 1 << 20
	maxQueryLength   = 10000
	maxHeaderCount   = 20
	maxURLLength     = 2048
)

// Option is one choice: the value that is stored and the label a person sees.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Source says where a field's choices come from.
type Source struct {
	Kind string `json:"kind"`

	// An HTTP API.
	URL       string            `json:"url,omitempty"`
	Method    string            `json:"method,omitempty"` // GET (default) or POST
	Headers   map[string]string `json:"headers,omitempty"`
	Body      string            `json:"body,omitempty"`
	ItemsPath string            `json:"items_path,omitempty"` // dot path to the list; empty = the reply itself
	LabelPath string            `json:"label_path,omitempty"` // dot path in each item; empty = value path
	ValuePath string            `json:"value_path,omitempty"` // dot path in each item; empty = the item itself

	// A saved database connection.
	SourceID    string `json:"source_id,omitempty"`
	Query       string `json:"query,omitempty"`
	LabelColumn string `json:"label_column,omitempty"` // empty = value column
	ValueColumn string `json:"value_column,omitempty"` // empty = first column

	// CacheSeconds is how long the choices are kept before they are loaded
	// again. 0 takes DefaultCacheTTL.
	CacheSeconds int `json:"cache_seconds,omitempty"`
}

// Dynamic reports whether the choices are loaded rather than typed in.
func (s *Source) Dynamic() bool {
	return s != nil && (s.Kind == KindAPI || s.Kind == KindDatabase)
}

// Validate refuses a source that could not be loaded, before anything is sent.
func (s *Source) Validate() error {
	if s == nil {
		return nil
	}
	if s.CacheSeconds < 0 || s.CacheSeconds > MaxCacheTTL {
		return fmt.Errorf("keep the choices for 0 to %d seconds", MaxCacheTTL)
	}
	switch s.Kind {
	case "", KindStatic:
		return nil
	case KindAPI:
		return s.validateAPI()
	case KindDatabase:
		return s.validateDatabase()
	}
	return fmt.Errorf("unknown option source %q", s.Kind)
}

func (s *Source) validateAPI() error {
	if strings.TrimSpace(s.URL) == "" {
		return errors.New("enter the API address")
	}
	if len(s.URL) > maxURLLength {
		return errors.New("the API address is too long")
	}
	switch s.method() {
	case "GET", "POST":
	default:
		return errors.New("the API method must be GET or POST")
	}
	if len(s.Headers) > maxHeaderCount {
		return fmt.Errorf("send at most %d headers", maxHeaderCount)
	}
	return nil
}

func (s *Source) validateDatabase() error {
	if strings.TrimSpace(s.SourceID) == "" {
		return errors.New("choose a database connection")
	}
	if strings.TrimSpace(s.Query) == "" {
		return errors.New("enter the query that lists the choices")
	}
	if len(s.Query) > maxQueryLength {
		return errors.New("the query is too long")
	}
	return nil
}

func (s *Source) method() string {
	if s.Method == "" {
		return "GET"
	}
	return strings.ToUpper(s.Method)
}

func (s *Source) ttlSeconds() int {
	if s.CacheSeconds == 0 {
		return DefaultCacheTTL
	}
	return s.CacheSeconds
}

// clip shortens text to MaxTextLength characters.
func clip(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > MaxTextLength {
		return string(r[:MaxTextLength])
	}
	return s
}

// add appends an option with a value, once per value.
func add(out []Option, seen map[string]bool, value, label string) []Option {
	value, label = clip(value), clip(label)
	if value == "" || seen[value] {
		return out
	}
	if label == "" {
		label = value
	}
	seen[value] = true
	return append(out, Option{Value: value, Label: label})
}
