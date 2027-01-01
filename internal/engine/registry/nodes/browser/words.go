// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package browser

import (
	"fmt"
	"net/url"
	"strings"
)

// title is the step in words, as the run history and a reviewer read it. It
// shows a step's value as it is written, tokens and all, so a secret in it
// stays a name.
func (s step) title() string {
	switch s.Action {
	case actGoto:
		return "Open " + bare(s.URL)
	case actClick:
		return "Click " + s.target()
	case actFill:
		return "Fill in " + s.target()
	case actSelect:
		return fmt.Sprintf("Choose %q in %s", s.Value, s.target())
	case actPress:
		return "Press " + s.Key
	case actWait:
		if s.Selector == "" {
			return fmt.Sprintf("Wait for the text %q", s.Text)
		}
		return "Wait for " + s.target()
	case actRead:
		return fmt.Sprintf("Read %s into %s", s.target(), s.As)
	case actTable:
		return fmt.Sprintf("Read the table %s into %s", s.target(), s.As)
	case actScreenshot:
		return "Take a screenshot"
	}
	return s.Action
}

func (s step) target() string {
	if s.Text != "" {
		return fmt.Sprintf("%s showing %q", s.Selector, s.Text)
	}
	return s.Selector
}

// title is the step's, with the element under the name the page gives it.
func (a action) title() string {
	s := a.step
	if a.secret {
		s.Value = mask
	}
	if a.name == "" {
		return s.title()
	}
	chosen := s.target()
	s.Selector, s.Text = fmt.Sprintf("%q", a.name), ""
	if a.fixed {
		s.Selector += " (" + chosen + ")"
	}
	return s.title()
}

func (a action) field() string {
	if a.name != "" {
		return a.name
	}
	return a.target()
}

// shown is the value as a reviewer may see it.
func (a action) shown() string {
	if a.secret {
		return mask
	}
	return clip(a.Value, maxEntryText)
}

// bare is a web address without what a page puts after it, which is where
// sessions and tokens go.
func bare(raw string) string {
	if strings.Contains(raw, "{{") {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "an unreadable address"
	}
	u.RawQuery, u.Fragment, u.User = "", "", nil
	return u.String()
}

// said is what the page asked in its own dialogs and what it was told.
func said(asked []string, yes bool) string {
	q := make([]string, len(asked))
	for i, a := range asked {
		q[i] = fmt.Sprintf("%q", a)
	}
	line := "The page asked " + strings.Join(q, ", ")
	if yes {
		return line + " and the robot agreed."
	}
	return line + ". Only a step marked as the one that submits agrees to such a question."
}
