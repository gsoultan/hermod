// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package pgxutil

import (
	"net/url"
	"regexp"
	"strings"
)

// sslModeAliases maps the spellings people type into an SSL Mode field to the
// libpq mode they mean. libpq, pgx and caduceus accept only the canonical
// names, so "disabled" failed every connection with "sslmode is not one of
// disable, allow, prefer, ...". Every alias for "no TLS" reads as disable, and
// every alias for "TLS on" reads as require, never anything weaker: an alias
// must not quietly lower the protection a user asked for. A value that is in
// neither list is left alone, so the driver still refuses it.
var sslModeAliases = map[string]string{
	"disabled": "disable",
	"off":      "disable",
	"false":    "disable",
	"no":       "disable",
	"none":     "disable",
	"0":        "disable",
	"required": "require",
	"enabled":  "require",
	"on":       "require",
	"true":     "require",
	"yes":      "require",
	"1":        "require",
}

// CanonicalSSLMode returns the libpq sslmode that mode means: the canonical
// names whatever their case, and the aliases in sslModeAliases. Anything else
// comes back unchanged for the driver to refuse.
func CanonicalSSLMode(mode string) string {
	m := strings.ToLower(strings.TrimSpace(mode))
	switch m {
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
		return m
	}
	if canonical, ok := sslModeAliases[m]; ok {
		return canonical
	}
	return mode
}

// dsnSSLMode matches an sslmode setting in a keyword/value connection string,
// with or without spaces around '=' and quotes around the value.
var dsnSSLMode = regexp.MustCompile(`(?i)(^|\s)sslmode\s*=\s*('[^']*'|\S+)`)

// NormalizeSSLMode rewrites connString's sslmode, in either URL or
// keyword/value form, to its canonical spelling (CanonicalSSLMode). The rest of
// the string is kept as it was.
func NormalizeSSLMode(connString string) string {
	if strings.Contains(connString, "://") {
		return normalizeURLSSLMode(connString)
	}
	return dsnSSLMode.ReplaceAllStringFunc(connString, func(match string) string {
		sub := dsnSSLMode.FindStringSubmatch(match)
		value := strings.Trim(sub[2], "'")
		return sub[1] + "sslmode=" + quoteDSNValue(CanonicalSSLMode(value))
	})
}

func normalizeURLSSLMode(connString string) string {
	u, err := url.Parse(connString)
	if err != nil {
		return connString
	}
	q := u.Query()
	mode, ok := q["sslmode"]
	if !ok || len(mode) == 0 {
		return connString
	}
	canonical := CanonicalSSLMode(mode[len(mode)-1])
	if canonical == mode[len(mode)-1] && len(mode) == 1 {
		return connString
	}
	q.Set("sslmode", canonical)
	u.RawQuery = q.Encode()
	return u.String()
}

// quoteDSNValue quotes a value that would otherwise not survive as one
// keyword/value field. A canonical mode never needs it; an unknown value the
// user typed with spaces does.
func quoteDSNValue(v string) string {
	if v != "" && !strings.ContainsAny(v, " \t'\\") {
		return v
	}
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(v) + "'"
}
