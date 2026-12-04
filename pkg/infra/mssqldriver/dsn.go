// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mssqldriver

import (
	"net/url"
	"strings"
)

// known are the settings caduceus reads, lower-cased, by every name it
// accepts. go-mssqldb ignored a setting it did not know, and knew more than
// caduceus does; caduceus refuses one it does not know.
var known = map[string]bool{
	"server": true, "data source": true, "address": true, "addr": true,
	"port": true, "user id": true, "uid": true, "user": true,
	"password": true, "pwd": true, "database": true, "initial catalog": true,
	"app name": true, "application name": true, "encrypt": true,
	"trustservercertificate": true, "trust server certificate": true,
	"connection timeout": true, "connect timeout": true, "dial timeout": true,
	"packet size": true, "statementcachecapacity": true, "maxvaluesize": true,
	"loc": true, "log": true, "keepalive": true, "workstation id": true,
}

// Normalize rewrites a go-mssqldb connection string, URL or ADO.NET form,
// into one caduceus reads with the same meaning.
//
//   - With no encrypt setting, go-mssqldb encrypted the login and trusted
//     whatever certificate the server showed. caduceus verifies it, and SQL
//     Server's own certificate is self-signed, so every connector Hermod
//     builds, which names no encrypt, would fail its TLS handshake. Such a
//     string gets TrustServerCertificate=true unless it says otherwise.
//   - encrypt=strict (TDS 8) becomes encrypt=true: caduceus has no strict
//     mode, and true is the nearest that still verifies.
//   - Settings caduceus does not know are dropped, as go-mssqldb dropped
//     the ones it did not know. Among them are certificate,
//     hostnameincertificate, failoverpartner and applicationintent, which
//     caduceus cannot honour; without them it verifies against the system's
//     roots and connects to the one server named.
func Normalize(dsn string) string {
	dsn = strings.TrimSpace(dsn)
	lower := strings.ToLower(dsn)
	switch {
	case strings.HasPrefix(lower, "sqlserver://"), strings.HasPrefix(lower, "mssql://"):
		return normalizeURL(dsn)
	case strings.HasPrefix(lower, "odbc:"):
		return normalizeADO(dsn[len("odbc:"):])
	default:
		return normalizeADO(dsn)
	}
}

func normalizeURL(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil {
		return dsn
	}
	values := url.Values{}
	for key, list := range u.Query() {
		values[key] = list
	}
	settings := make(map[string]string, len(values))
	for key, list := range values {
		lk := strings.ToLower(key)
		if !known[lk] {
			values.Del(key)
			continue
		}
		settings[lk] = list[len(list)-1]
	}
	applyDefaults(settings, func(key, value string) { setURL(values, key, value) })
	u.RawQuery = values.Encode()
	return u.String()
}

// setURL replaces key, whatever its case, with value.
func setURL(values url.Values, key, value string) {
	for k := range values {
		if strings.EqualFold(k, key) {
			values.Del(k)
		}
	}
	values.Set(key, value)
}

func applyDefaults(settings map[string]string, set func(key, value string)) {
	encrypt, hasEncrypt := settings["encrypt"]
	_, hasTrust := settings["trustservercertificate"]
	if !hasTrust {
		_, hasTrust = settings["trust server certificate"]
	}
	if strings.EqualFold(encrypt, "strict") {
		set("encrypt", "true")
	}
	if !hasEncrypt && !hasTrust {
		set("TrustServerCertificate", "true")
	}
}

func normalizeADO(dsn string) string {
	type part struct{ key, value string }
	var parts []part
	settings := map[string]string{}
	for raw := range strings.SplitSeq(dsn, ";") {
		key, value, ok := strings.Cut(raw, "=")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		lk := strings.ToLower(key)
		if !known[lk] {
			continue
		}
		settings[lk] = value
		parts = append(parts, part{key, value})
	}
	applyDefaults(settings, func(key, value string) {
		for i := range parts {
			if strings.EqualFold(parts[i].key, key) {
				parts[i].value = value
				return
			}
		}
		parts = append(parts, part{key, value})
	})
	var b strings.Builder
	for i, p := range parts {
		if i > 0 {
			b.WriteByte(';')
		}
		b.WriteString(p.key)
		b.WriteByte('=')
		b.WriteString(p.value)
	}
	return b.String()
}
