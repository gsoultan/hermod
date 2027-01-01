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
	"context"
	"database/sql"
	"errors"
	"time"
)

// Timeout bounds one check. Every query reads catalog views and answers in
// milliseconds; the bound is for a server that does not answer at all.
const Timeout = 10 * time.Second

// ErrUnsupported is returned for a database this package cannot check.
var ErrUnsupported = errors.New("checking change capture is supported on PostgreSQL, SQL Server, MySQL/MariaDB, MongoDB and Oracle")

// EngineFor maps a database/sql driver name, or "mongodb", to the engine
// checked, or false.
func EngineFor(driver string) (Engine, bool) {
	switch driver {
	case "pgx", "postgres":
		return EnginePostgres, true
	case "sqlserver", "mssql":
		return EngineSQLServer, true
	case "mysql":
		return EngineMySQL, true
	case "mongodb":
		return EngineMongoDB, true
	case "oracle":
		return EngineOracle, true
	default:
		return "", false
	}
}

// Run checks the database db reaches. driver is its database/sql driver
// name. Nothing on the database is changed. MongoDB is not a database/sql
// database; see runMongo.
func Run(ctx context.Context, driver string, db *sql.DB, in Input) (Report, error) {
	engine, ok := EngineFor(driver)
	if !ok || engine == EngineMongoDB {
		return Report{}, ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	in = in.normalized()
	var (
		r   Report
		err error
	)
	switch engine {
	case EnginePostgres:
		var s pgSnapshot
		if s, err = readPostgres(ctx, db); err == nil {
			r = assessPostgres(s, in)
		}
	case EngineSQLServer:
		var s msSnapshot
		if s, err = readSQLServer(ctx, db); err == nil {
			r = assessSQLServer(s, in)
		}
	case EngineMySQL:
		var s mySnapshot
		if s, err = readMySQL(ctx, db); err == nil {
			err = s.readPlaces(ctx, db, in.Owners.Places, in.binlogCreated)
			r = assessMySQL(s, in)
		}
	case EngineOracle:
		var s oraSnapshot
		if s, err = readOracle(ctx, db, in.Owners.Places); err == nil {
			r = assessOracle(s, in)
		}
	}
	if err != nil {
		return Report{}, err
	}
	r.CheckedAt = in.Now.UTC()
	return r, nil
}

// runMongo is Run for the MongoDB deployment at uri.
func runMongo(ctx context.Context, uri string, in Input) (Report, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	in = in.normalized()
	s, err := readMongo(ctx, uri)
	if err != nil {
		return Report{}, err
	}
	r := assessMongo(s, in)
	r.CheckedAt = in.Now.UTC()
	return r, nil
}
