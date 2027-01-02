// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mysql

import (
	"context"
	"database/sql"
	"strconv"

	"github.com/go-mysql-org/go-mysql/mysql"
	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/infra/mysqldriver"
)

// erUnknownSystemVariable is MySQL's error for a variable the server does
// not have, as MariaDB answers @@server_uuid.
const erUnknownSystemVariable = 1193

// serverIdentity names the server a binlog belongs to: its server_uuid, or
// on MariaDB, which has none, its server_id, which replication requires to
// differ between a primary and its replicas.
func serverIdentity(ctx context.Context, db *sql.DB) (string, error) {
	var uuid string
	err := db.QueryRowContext(ctx, "SELECT @@server_uuid").Scan(&uuid)
	if err == nil {
		return uuid, nil
	}
	if code, ok := mysqldriver.ErrorCode(err); !ok || code != erUnknownSystemVariable {
		return "", err
	}
	var id uint64
	if err := db.QueryRowContext(ctx, "SELECT @@server_id").Scan(&id); err != nil {
		return "", err
	}
	return "server_id " + strconv.FormatUint(id, 10), nil
}

// serverMoved reports whether a position saved on server was is now being
// followed on server now. An unknown identity, on either side, is not a move:
// a state saved before identities were kept has none.
func serverMoved(was, now string) bool {
	return was != "" && now != "" && was != now
}

// movedKey is what a person accepts to continue on server now.
func movedKey(now string) string { return "server:" + now }

// serverGap describes what a failover from was to now cost.
func serverGap(last mysql.Position, was, now string) *hermod.ChangesMissing {
	return &hermod.ChangesMissing{
		Engine:     "mysql",
		LastRead:   positionText(last) + " on " + was,
		OldestKept: "the current position on " + now,
		Cause: "the database moved to another server (" + was + " is now " + now +
			"), whose binary log positions are not the old server's",
		Accept: movedKey(now),
		Fix: "A failover moves the binary log to another server. Re-read the tables to recover what " +
			"changed around the switch, and point the source at an address that follows the primary." + gtidFix,
	}
}

// gtidFix is how to keep the next failover from stopping the flow.
const gtidFix = " On MySQL, gtid_mode = ON on every server lets Hermod go on by itself after the next failover."

// followServer checks that the saved position belongs to the server now
// answering. On another server it stops with a gap, until a person accepts
// continuing there, from its current position. The caller holds m.mu.
func (m *MySQLSource) followServer(now string) error {
	// GTIDs without a position are what a failover leaves until the new
	// server's first event; without GTIDs there, nothing says where to go on.
	lostPlace := m.ackedPos.Name == "" && !noGTIDs(m.readGTIDs())
	if lostPlace || m.ackedPos.Name != "" && serverMoved(m.server, now) {
		if m.acceptedGap != movedKey(now) {
			return serverGap(m.ackedPos, m.server, now)
		}
		m.logLocked("WARN", "Continuing on a new server from its current position, as a person accepted the gap",
			"was", m.server, "now", now)
		m.ackedPos = mysql.Position{}
	}
	return nil
}
