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
	"errors"
	"strconv"
	"strings"

	"github.com/go-mysql-org/go-mysql/mysql"
	"github.com/gsoultan/hermod"
)

// binlogStart is the offset of the first event in a binlog file, just past
// its four-byte magic header.
const binlogStart = 4

// binlogResume decides where a resumed reader starts. last is where it
// stopped, oldest the oldest binlog the server still keeps, and accepted the
// position a person agreed to continue from after a gap ("file:pos", empty if
// none). missing is true when changes after last were purged and nobody has
// accepted losing them.
func binlogResume(last mysql.Position, oldest, accepted string) (start mysql.Position, missing bool) {
	if oldest == "" || !binlogOlder(last.Name, oldest) {
		return last, false
	}
	from := mysql.Position{Name: oldest, Pos: binlogStart}
	if accepted == positionText(from) {
		return from, false
	}
	return mysql.Position{}, true
}

// binlogOlder reports whether binlog file a comes before b. The names share a
// base and end in a sequence number, which can outgrow its zero padding, so
// the number is compared rather than the text.
func binlogOlder(a, b string) bool {
	na, oka := binlogSeq(a)
	nb, okb := binlogSeq(b)
	if oka && okb {
		return na < nb
	}
	return a < b
}

func binlogSeq(name string) (uint64, bool) {
	i := strings.LastIndexByte(name, '.')
	if i < 0 {
		return 0, false
	}
	n, err := strconv.ParseUint(name[i+1:], 10, 64)
	return n, err == nil
}

func positionText(p mysql.Position) string {
	return p.Name + ":" + strconv.FormatUint(uint64(p.Pos), 10)
}

// binlogGap describes changes purged between last and the oldest binlog kept.
func binlogGap(last mysql.Position, oldest string) *hermod.ChangesMissing {
	return &hermod.ChangesMissing{
		Engine:     "mysql",
		LastRead:   positionText(last),
		OldestKept: positionText(mysql.Position{Name: oldest, Pos: binlogStart}),
		Cause:      "MySQL purged the binary logs that held them before Hermod read them",
	}
}

// oldestBinlog is the first file SHOW BINARY LOGS lists. Its column count
// differs by version (8.0 adds Encrypted), so only the first is read.
func oldestBinlog(ctx context.Context, db *sql.DB) (string, error) {
	rows, err := db.QueryContext(ctx, "SHOW BINARY LOGS")
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		return "", err
	}
	if !rows.Next() {
		return "", errors.Join(errors.New("the server lists no binary logs"), rows.Err())
	}
	vals := make([]any, len(cols))
	var name string
	vals[0] = &name
	for i := 1; i < len(vals); i++ {
		vals[i] = new(sql.RawBytes)
	}
	if err := rows.Scan(vals...); err != nil {
		return "", err
	}
	return name, nil
}

// SetAcceptedGap records the position ("file:pos", as the gap reported it) a
// person agreed to continue from after a purge. A later gap, past a newer
// oldest binlog, is reported again.
func (m *MySQLSource) SetAcceptedGap(pos string) {
	m.mu.Lock()
	m.acceptedGap = strings.TrimSpace(pos)
	m.mu.Unlock()
}
