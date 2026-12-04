// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mysqldriver

import (
	"net/url"
	"strings"
	"time"
)

// Options are what Normalize learns from a connection string that the
// compatibility hooks need.
type Options struct {
	// ParseTime is go-sql-driver's parseTime: DATE, DATETIME and TIMESTAMP
	// read as time.Time. Without it they read as their text.
	ParseTime bool
	// Location is the zone loc names, UTC by default, as both drivers have it.
	Location *time.Location
}

// dropped are go-sql-driver parameters caduceus has no meaning for and does
// not ignore: it would send each as a session variable, and the server would
// refuse the connection with "Unknown system variable".
var dropped = map[string]bool{
	"parseTime":                true,
	"allowAllFiles":            true,
	"allowFallbackToPlaintext": true,
	"compress":                 true,
	"connectionAttributes":     true,
	"serverPubKey":             true,
	"timeTruncate":             true,
}

// Normalize rewrites a go-sql-driver connection string into one caduceus
// reads with the same meaning, and says what it learned.
//
// go-sql-driver's defaults, which every stored MySQL and MariaDB connector
// was written against, differ from caduceus's in three places, and each is
// set here unless the string says otherwise:
//
//   - tls=false. go-sql-driver used no TLS unless asked; caduceus prefers it,
//     which fails outright on a server whose TLS the Go runtime refuses (an
//     old MySQL 5.7 that offers TLS 1.0 alone).
//   - allowPublicKeyRetrieval=true. Without TLS, a caching_sha2_password
//     login (MySQL 8's default) needs the server's RSA key. go-sql-driver
//     asked the server for it; caduceus refuses to unless told.
//   - statementCacheCapacity=-1. go-sql-driver prepared and closed every
//     statement. Kept statements are re-executed with the parameter types of
//     their first run on MySQL 8, so a JSON column written "7" after 3.5 is
//     refused ("Invalid JSON text"), and every kept statement counts against
//     the server-wide max_prepared_stmt_count, shared by all of Hermod's
//     connections.
func Normalize(dsn string) (string, Options) {
	opts := Options{Location: time.UTC}
	head, query := splitQuery(dsn)
	values, err := url.ParseQuery(query)
	if err != nil {
		// Leave it to the driver to report; it says why without echoing
		// the string, which holds the password.
		return dsn, opts
	}
	if v := values.Get("parseTime"); v != "" {
		opts.ParseTime = v == "true" || v == "1" || strings.EqualFold(v, "true")
	}
	if v := values.Get("loc"); v != "" {
		if loc, err := time.LoadLocation(v); err == nil {
			opts.Location = loc
		}
	}
	for key := range dropped {
		values.Del(key)
	}
	if !values.Has("tls") && !values.Has("ssl-mode") && !values.Has("sslmode") {
		values.Set("tls", "false")
	}
	setDefault(values, "allowPublicKeyRetrieval", "true")
	setDefault(values, "statementCacheCapacity", "-1")
	return head + "?" + values.Encode(), opts
}

func setDefault(values url.Values, key, value string) {
	if !values.Has(key) {
		values.Set(key, value)
	}
}

// splitQuery splits dsn at the '?' that follows its last '/', which is where
// both go-sql-driver and caduceus look for parameters: a password may hold a
// '?' of its own.
func splitQuery(dsn string) (head, query string) {
	slash := strings.LastIndexByte(dsn, '/')
	q := strings.IndexByte(dsn[slash+1:], '?')
	if q < 0 {
		return dsn, ""
	}
	q += slash + 1
	return dsn[:q], dsn[q+1:]
}
