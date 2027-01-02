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
	"fmt"
	"math/rand/v2"
	"net"
	"strconv"
	"time"

	"github.com/go-mysql-org/go-mysql/mysql"
	"github.com/go-mysql-org/go-mysql/replication"
	"github.com/gsoultan/hermod/pkg/infra/mysqldriver"
	gomysqllog "github.com/siddontang/go-log/log"
)

// SavedPlace is the binlog file a source's saved state resumes in, and the
// server that file is on ("" when the state does not say); false when the
// state holds no place.
func SavedPlace(state map[string]string) (file, server string, ok bool) {
	return state["binlog_file"], state["server"], state["binlog_file"] != ""
}

// ServerIdentity names the server db is connected to, as a saved state does.
func ServerIdentity(ctx context.Context, db *sql.DB) (string, error) { return serverIdentity(ctx, db) }

// BinlogOlder reports whether binlog file a comes before b.
func BinlogOlder(a, b string) bool { return binlogOlder(a, b) }

// BinlogCreated is when the server started writing a binlog file, which is
// also when it finished the one before: what a file's age is counted from.
// No statement says it, so it is read the way a replica does, from the event
// that opens the file, and the connection is closed again.
func BinlogCreated(ctx context.Context, dsn, file string) (time.Time, error) {
	cfg, err := mysqldriver.ParseConfig(dsn)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse mysql dsn: %w", err)
	}
	sc := replication.BinlogSyncerConfig{
		// Far above the ids people give replicas and the ones a source
		// picks, as the server drops a reader whose id is taken.
		ServerID:         rand.Uint32N(1<<30) + 1<<30, //nolint:gosec // a replica id must be unused, not secret
		Flavor:           mysql.MySQLFlavor,
		Host:             cfg.Address,
		User:             cfg.User,
		Password:         cfg.Password,
		DisableRetrySync: true,
		ReadTimeout:      binlogReadTimeout,
		Logger:           gomysqllog.NewDefault(&gomysqllog.NullHandler{}),
	}
	if host, port, err := net.SplitHostPort(cfg.Address); err == nil {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			return time.Time{}, fmt.Errorf("port %q: %w", port, err)
		}
		sc.Host, sc.Port = host, uint16(n)
	}
	syncer := replication.NewBinlogSyncer(sc)
	defer syncer.Close()
	stream, err := syncer.StartSync(mysql.Position{Name: file, Pos: binlogStart})
	if err != nil {
		return time.Time{}, fmt.Errorf("read binlog %s: %w", file, err)
	}
	for range 10 {
		ev, err := stream.GetEvent(ctx)
		if err != nil {
			return time.Time{}, fmt.Errorf("read binlog %s: %w", file, err)
		}
		// The server first announces the file with an event it makes up,
		// which carries no time.
		if ev.Header.EventType == replication.FORMAT_DESCRIPTION_EVENT && ev.Header.Timestamp > 0 {
			return time.Unix(int64(ev.Header.Timestamp), 0).UTC(), nil
		}
	}
	return time.Time{}, errors.New("binlog " + file + " does not say when it was started")
}
