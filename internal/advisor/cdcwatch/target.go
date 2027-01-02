// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package cdcwatch

import (
	"net"
	"net/url"
	"strings"
)

// Target names the database a connection string reaches, without its
// credentials: Key is "engine|host:port|database", lowercased, so two
// sources on one database share it. User is the login, for telling which
// binlog reader is Hermod's.
type Target struct {
	Key  string
	User string
}

var defaultPorts = map[Engine]string{EnginePostgres: "5432", EngineSQLServer: "1433", EngineMySQL: "3306", EngineOracle: "1521"}

// TargetOf parses the forms Hermod builds: URLs (postgres://, sqlserver://,
// oracle://, mongodb:// with one host or several), PostgreSQL key=value strings, and Go MySQL DSNs
// (user:pass@tcp(host:port)/db).
func TargetOf(driver, connStr string) Target {
	engine, _ := EngineFor(driver)
	if engine == EngineMongoDB {
		return fromMongoURI(connStr)
	}
	var host, port, db, user string
	switch {
	case strings.Contains(connStr, "://"):
		host, port, db, user = fromURL(connStr)
	case engine == EngineMySQL:
		host, port, db, user = fromMySQLDSN(connStr)
	default:
		host, port, db, user = fromKeyValue(connStr)
	}
	if port == "" {
		port = defaultPorts[engine]
	}
	key := strings.ToLower(string(engine) + "|" + net.JoinHostPort(host, port) + "|" + db)
	// JoinHostPort brackets IPv6 hosts only; a plain host reads as host:port.
	return Target{Key: key, User: user}
}

func fromURL(s string) (host, port, db, user string) {
	u, err := url.Parse(s)
	if err != nil {
		return "", "", "", ""
	}
	host, port = u.Hostname(), u.Port()
	db = strings.TrimPrefix(u.Path, "/")
	if d := u.Query().Get("database"); d != "" {
		db = d
	}
	if u.User != nil {
		user = u.User.Username()
	}
	return host, port, db, user
}

func fromKeyValue(s string) (host, port, db, user string) {
	for _, f := range strings.Fields(s) {
		k, v, ok := strings.Cut(f, "=")
		if !ok {
			continue
		}
		v = strings.Trim(v, "'")
		switch strings.ToLower(k) {
		case "host":
			host = v
		case "port":
			port = v
		case "dbname", "database":
			db = v
		case "user":
			user = v
		}
	}
	return host, port, db, user
}

func fromMySQLDSN(s string) (host, port, db, user string) {
	at := strings.LastIndex(s, "@")
	cred, rest := "", s
	if at >= 0 {
		cred, rest = s[:at], s[at+1:]
	}
	user, _, _ = strings.Cut(cred, ":")
	addr, path, _ := strings.Cut(rest, "/")
	if open := strings.Index(addr, "("); open >= 0 {
		addr = strings.TrimSuffix(addr[open+1:], ")")
	}
	if h, p, err := net.SplitHostPort(addr); err == nil {
		host, port = h, p
	} else {
		host = addr
	}
	db, _, _ = strings.Cut(path, "?")
	return host, port, db, user
}

// fromMongoURI names a deployment by its hosts alone: one oplog serves every
// database on it.
func fromMongoURI(s string) Target {
	_, rest, _ := strings.Cut(s, "://")
	if i := strings.IndexAny(rest, "/?"); i >= 0 {
		rest = rest[:i]
	}
	cred, hosts := "", rest
	if at := strings.LastIndex(rest, "@"); at >= 0 {
		cred, hosts = rest[:at], rest[at+1:]
	}
	user, _, _ := strings.Cut(cred, ":")
	return Target{Key: strings.ToLower(string(EngineMongoDB) + "|" + hosts + "|"), User: user}
}
