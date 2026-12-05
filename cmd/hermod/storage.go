// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
	storagemongo "github.com/gsoultan/hermod/internal/storage/mongodb"
	storagepebble "github.com/gsoultan/hermod/internal/storage/pebble"
	storagesql "github.com/gsoultan/hermod/internal/storage/sql"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type userLister interface {
	ListUsers(ctx context.Context, filter storage.CommonFilter) ([]storage.User, int, error)
}

func computeSetupStatus(ctx context.Context, store userLister, configuredFlag bool) (bool, bool) {
	if !configuredFlag {
		return false, false
	}
	if store == nil {
		return true, true
	}
	users, _, err := store.ListUsers(ctx, storage.CommonFilter{Limit: 1})
	if err != nil {
		return true, true
	}
	return true, len(users) > 0
}

func initStorage(dbType, dbConn string) (storage.Storage, error) {
	var store storage.Storage
	var err error

	// Pebble is a log store, not a metadata store. It implements 16 of the
	// Storage interface's 100 methods — logs, audit logs, traces and the
	// lifecycle calls — and returns "not implemented" for the other 84,
	// including everything to do with sources, sinks, workflows and users.
	//
	// The HTTP layer already refuses it for this reason
	// (internal/infra/transport/http/infra.go: "pebble is only supported for
	// logging database"), but the flag advertised it alongside the real
	// database types and this function built it regardless. The result started
	// cleanly and then failed every operation — and worse, computeSetupStatus
	// treats a ListUsers error as "configured, with users", so the server also
	// reported itself set up while being unable to authenticate anyone.
	//
	// Refusing here, where the choice is made, is the difference between a
	// server that will not start and one that lies about being ready.
	if dbType == "pebble" {
		return nil, errors.New("pebble is a logging store, not a metadata store: it cannot " +
			"hold sources, sinks, workflows or users. Use sqlite, postgres, mysql, mariadb " +
			"or mongodb for --db-type")
	}

	switch dbType {
	case "mongodb":
		store, err = initNoSQLStorage(dbType, dbConn)
	default:
		store, err = initSQLStorage(dbType, dbConn)
	}

	if err != nil {
		return store, err
	}
	return postInitStorage(store)
}

func initNoSQLStorage(dbType, dbConn string) (storage.Storage, error) {
	if dbType == "mongodb" {
		client, err := mongo.Connect(options.Client().ApplyURI(dbConn))
		if err != nil {
			return nil, fmt.Errorf("failed to connect to MongoDB: %w", err)
		}
		dbName := "hermod"
		if parts := strings.Split(dbConn, "/"); len(parts) > 3 {
			dbName = strings.Split(parts[3], "?")[0]
		}
		return storagemongo.NewMongoStorage(client, dbName), nil
	}
	store, err := storagepebble.NewPebbleStorage(dbConn)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize Pebble storage: %w", err)
	}
	return store, nil
}

func initSQLStorage(dbType, dbConn string) (storage.Storage, error) {
	driver, conn := getSQLDriverAndConn(dbType, dbConn)
	if driver == "" {
		// sql.Open("") answers `unknown driver "" (forgotten import?)`, which
		// names neither the setting that is wrong nor the value in it, and
		// blames a missing import that is not missing. Refuse by name, the way
		// a pebble metadata store is refused.
		//
		// mssql is the value that makes this reachable: InitSQLStorage
		// (internal/infra/transport/http/infra.go:701) maps it onto the
		// sqlserver driver, so the same configuration works through the
		// settings API and dies here. Hermod documents MSSQL as a source and a
		// sink, and its database picker offers only the three below, so this
		// path is the one that matches what is actually claimed — but the two
		// disagreeing is worth knowing about.
		return nil, fmt.Errorf("unsupported database type %q for the metadata store: "+
			"Hermod keeps its catalogue in sqlite, postgres, mysql (or mariadb), or mongodb. "+
			"MSSQL is supported as a source and as a sink, not as the metadata store", dbType)
	}
	db, err := sql.Open(driver, storagesql.PlatformDSN(driver, conn))
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	configureSQLDB(db, dbType)
	return storagesql.NewSQLStorage(db, driver, storagesql.WithDSN(conn)), nil
}

func getSQLDriverAndConn(dbType, dbConn string) (string, string) {
	switch dbType {
	case "sqlite":
		if !strings.Contains(dbConn, "?") {
			busy := os.Getenv("HERMOD_SQLITE_BUSY_TIMEOUT_MS")
			if busy == "" {
				busy = "2000"
			}
			dbConn += fmt.Sprintf("?_pragma=journal_mode(WAL)&_pragma=busy_timeout(%s)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)", busy)
		}
		return "sqlite", dbConn
	case "postgres":
		return "pgx", dbConn
	case "mysql", "mariadb":
		return "mysql", dbConn
	}
	return "", dbConn
}

func configureSQLDB(db *sql.DB, dbType string) {
	if dbType == "sqlite" {
		db.SetMaxOpenConns(4)
		db.SetMaxIdleConns(1)
	} else {
		db.SetMaxOpenConns(20)
		db.SetMaxIdleConns(10)
		db.SetConnMaxIdleTime(60 * time.Second)
	}
}

func postInitStorage(store storage.Storage) (storage.Storage, error) {
	s, ok := store.(interface{ Init(context.Context) error })
	if !ok {
		return store, nil
	}
	initTimeout := 5000
	if v := os.Getenv("HERMOD_STORAGE_INIT_TIMEOUT_MS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			initTimeout = n
		}
	}
	ctx := context.Background()
	if initTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(initTimeout)*time.Millisecond)
		defer cancel()
	}
	if err := s.Init(ctx); err != nil {
		return store, fmt.Errorf("failed to initialize storage: %w", err)
	}
	return store, nil
}

func retryInit(ctx context.Context, store storage.Storage, name string, logger hermod.Logger) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := store.Init(ctx); err == nil {
				logger.Info("Successfully initialized storage after retry", "type", name)
				return
			}
		}
	}
}
