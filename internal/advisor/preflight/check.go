// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package preflight checks, before a source is saved, that its database is
// set up for change capture: what would otherwise surface only when a flow
// first started, as a raw error from the server.
package preflight

import "errors"

// Status is how a check came out.
type Status string

const (
	// OK passed.
	OK Status = "ok"
	// Warn passed with a caveat a person should know about.
	Warn Status = "warn"
	// Err fails: change capture will not work, or will harm the database.
	Err Status = "err"
)

// Check is one line of a pre-flight report.
type Check struct {
	Status Status `json:"status"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	// Fix is a command that puts it right, when there is one.
	Fix string `json:"fix,omitempty"`
}

// Report is every check for one source.
type Report struct {
	Engine string  `json:"engine"`
	Checks []Check `json:"checks"`
}

// Blocking reports whether any check failed. A source that fails one may
// still be saved without change capture.
func (r Report) Blocking() bool {
	for _, c := range r.Checks {
		if c.Status == Err {
			return true
		}
	}
	return false
}

func (r *Report) add(s Status, title, detail, fix string) {
	r.Checks = append(r.Checks, Check{Status: s, Title: title, Detail: detail, Fix: fix})
}

// ErrUnsupported is returned for a source type with no pre-flight checks.
var ErrUnsupported = errors.New("no change capture checks for this source type")
