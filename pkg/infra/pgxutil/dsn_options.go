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

import "github.com/gsoultan/caduceus"

// DSNOptions are ConnOptions for a connection string: a declared or detected
// pooler turns the statement cache off, and so does the DSN itself when it
// carries pgx's statement_cache_capacity=0 or a default_query_exec_mode other
// than cache_statement, read as caduceus.ParseOptions reads them. Hermod's
// own keys are stripped first. An unknown default_query_exec_mode is an
// error, as it is for caduceus.ParsePoolConfig and the database/sql driver.
func DSNOptions(connString string, pooled bool) (caduceus.Options, error) {
	cleaned, _ := stripPoolerParams(connString)
	options, err := caduceus.ParseOptions(cleaned)
	if err != nil {
		return caduceus.Options{}, err
	}
	if pooled {
		options.StatementCacheCapacity = ConnOptions(true).StatementCacheCapacity
	}
	return options, nil
}
