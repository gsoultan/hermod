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
	"github.com/gsoultan/caduceus"
	"github.com/gsoultan/caduceus/wire"
)

// ParseWireConfig is ParseConfigAs for a caduceus connection: Hermod's own
// keys (the pooler markers and pool_lookup_reserve) are stripped, which a
// server would refuse as startup parameters, and the connection is named
// appName unless the DSN or PGAPPNAME already names it. The second result
// reports whether the string declares a pooler.
//
// caduceus drops the settings only pgx read (pool_max_conns,
// statement_cache_capacity and the like), so a string written for pgx
// connects unchanged.
func ParseWireConfig(connString, appName string) (*wire.Config, bool, error) {
	cleaned, pooled := stripPoolerParams(connString)
	cfg, err := wire.ParseConfig(cleaned)
	if err != nil {
		return nil, pooled, err
	}
	nameWireConnection(cfg, appName)
	return cfg, pooled, nil
}

// nameWireConnection sets application_name unless the DSN or PGAPPNAME did:
// wire.ParseConfig has already read both into RuntimeParams.
func nameWireConnection(cfg *wire.Config, appName string) {
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	if cfg.RuntimeParams["application_name"] == "" {
		cfg.RuntimeParams["application_name"] = appName
	}
}

// ConnOptions are the options of a caduceus connection, or of a pool of them:
// behind a transaction or statement pooler no prepared statement is kept on
// the server, so nothing outlives the Sync that the pooler may hand to another
// server connection.
func ConnOptions(pooled bool) caduceus.Options {
	if pooled {
		return caduceus.Options{StatementCacheCapacity: -1}
	}
	return caduceus.Options{}
}
