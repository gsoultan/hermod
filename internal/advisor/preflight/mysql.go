// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package preflight

import (
	"fmt"
	"strings"
	"time"
)

// myFacts is what a MySQL or MariaDB server says about its readiness.
type myFacts struct {
	LogBin           bool
	Format, RowImage string
	// GTIDMode is gtid_mode; empty on MariaDB, which has none.
	GTIDMode string
	// ExpireSeconds is how long binary logs are kept; 0 is forever.
	ExpireSeconds int64
	// Account is CURRENT_USER() quoted as 'user'@'host'.
	Account string
	Grants  []string
}

// shortRetention is when a stopped flow risks finding its binlog purged.
// gtidModeFix turns GTIDs on without a restart; each step is refused unless
// the one before it was done.
const gtidModeFix = "SET GLOBAL enforce_gtid_consistency = ON; SET GLOBAL gtid_mode = OFF_PERMISSIVE; " +
	"SET GLOBAL gtid_mode = ON_PERMISSIVE; SET GLOBAL gtid_mode = ON; -- on every server, and in my.cnf"

const shortRetention = 24 * time.Hour

func assessMySQL(f myFacts) Report {
	r := Report{Engine: "mysql"}
	if f.LogBin {
		r.add(OK, "The binary log is on", "", "")
	} else {
		r.add(Err, "The binary log is off", "Change capture reads the binary log. Turning it on takes a restart.",
			"# my.cnf, [mysqld]: log_bin = binlog, server_id = 1; then restart")
	}
	if strings.EqualFold(f.Format, "ROW") {
		r.add(OK, "binlog_format is ROW", "", "")
	} else {
		r.add(Err, "binlog_format is "+f.Format, "Change capture needs each row's values, which only ROW format records.",
			"SET GLOBAL binlog_format = 'ROW'; -- and in my.cnf, so it survives a restart")
	}
	if strings.EqualFold(f.RowImage, "FULL") || f.RowImage == "" {
		r.add(OK, "binlog_row_image is FULL", "", "")
	} else {
		r.add(Warn, "binlog_row_image is "+f.RowImage, "An update carries only the columns it changed, so the others arrive empty.",
			"SET GLOBAL binlog_row_image = 'FULL'; -- and in my.cnf")
	}
	switch {
	case f.GTIDMode == "":
	case strings.EqualFold(f.GTIDMode, "ON"):
		r.add(OK, "gtid_mode is ON", "", "")
	default:
		r.add(Warn, "gtid_mode is "+f.GTIDMode, "After a failover to a replica the flow stops until someone chooses how to go on. "+
			"With GTIDs on every server it goes on by itself.", gtidModeFix)
	}
	if canReadBinlog(f.Grants) {
		r.add(OK, "Account can read the binary log", "", "")
	} else {
		r.add(Err, f.Account+" cannot read the binary log", "It needs REPLICATION SLAVE and REPLICATION CLIENT on *.*.",
			fmt.Sprintf("GRANT REPLICATION SLAVE, REPLICATION CLIENT ON *.* TO %s;", f.Account))
	}
	kept := time.Duration(f.ExpireSeconds) * time.Second
	switch {
	case f.ExpireSeconds == 0:
		r.add(OK, "Binary logs are kept until purged", "", "")
	case kept < shortRetention:
		r.add(Warn, "Binary logs are kept for "+span(kept), "A flow stopped for longer finds the changes it missed purged.",
			"SET GLOBAL binlog_expire_logs_seconds = 604800; -- 7 days")
	default:
		r.add(OK, "Binary logs are kept for "+span(kept), "", "")
	}
	return r
}

// canReadBinlog reads SHOW GRANTS for a global grant of both privileges.
func canReadBinlog(grants []string) bool {
	var slave, client bool
	for _, g := range grants {
		u := strings.ToUpper(g)
		if !strings.Contains(u, " ON *.* ") {
			continue
		}
		if strings.Contains(u, "ALL PRIVILEGES") {
			return true
		}
		slave = slave || strings.Contains(u, "REPLICATION SLAVE") || strings.Contains(u, "REPLICATION REPLICA")
		client = client || strings.Contains(u, "REPLICATION CLIENT") || strings.Contains(u, "BINLOG MONITOR")
	}
	return slave && client
}

func span(d time.Duration) string {
	if d >= 48*time.Hour {
		return fmt.Sprintf("%d days", int(d.Hours()/24))
	}
	return fmt.Sprintf("%d hours", int(d.Hours()))
}
