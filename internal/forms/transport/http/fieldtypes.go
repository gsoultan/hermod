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
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var phoneChars = regexp.MustCompile(`^\+?[0-9 ()\-.]+$`)

// phone is kept as text: a leading + or 0 is part of the number, and a
// number type would drop both.
func phone(f FormField, s string) (string, error) {
	s = strings.TrimSpace(s)
	digits := strings.Count(s, "") - 1 - len(strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return -1
		}
		return r
	}, s))
	if len(s) > 20 || !phoneChars.MatchString(s) || digits < 6 || digits > 15 {
		return "", answerErr(f, "enter a phone number")
	}
	return s, nil
}

// webAddress takes only an http or https address with a host, so a stored
// answer shown as a link cannot run script.
func webAddress(f FormField, s string) (string, error) {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil || len(s) > 2048 || (u.Scheme != "http" && u.Scheme != "https") || !strings.Contains(u.Host, ".") {
		return "", answerErr(f, "enter a web address starting with https://")
	}
	return s, nil
}

// ratingMax is how many stars a rating shows: five unless set, at most ten.
func ratingMax(f FormField) int {
	if f.Max >= 2 && f.Max <= 10 {
		return int(f.Max)
	}
	return 5
}

func rating(f FormField, s string) (any, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if top := ratingMax(f); err != nil || n < 1 || n > top {
		return nil, answerErr(f, "choose from 1 to %d", top)
	}
	return float64(n), nil
}

// consent is a box a person ticks: true when ticked, and a required one
// must be.
func consent(f FormField, s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "on", "yes", "true", "1":
		return true, nil
	}
	if f.Required {
		return false, answerErr(f, "this field is required")
	}
	return false, nil
}
