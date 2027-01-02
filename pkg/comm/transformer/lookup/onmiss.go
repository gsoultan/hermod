// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package lookup

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/transformer/core"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// LookupMisses counts lookups that produced no value, whatever the configured
// policy. A pipeline can be healthy by every other measure while quietly
// enriching nothing; this is the number that says so.
var LookupMisses atomic.Int64

// missPolicy decides what happens when a lookup cannot produce a value.
//
// Every failure used to be silent success: a key path that resolved to nil, an
// absent config, a row that was not found — all returned the message unchanged
// with a nil error, so an unenriched record reached the sink looking exactly
// like an enriched one. For an enrichment step that is the worst available
// default, because nothing downstream can tell the two apart.
type missPolicy int

const (
	// missPassthrough emits the message unchanged. The historical behaviour,
	// kept because it is legitimately what some pipelines want — now chosen
	// rather than assumed.
	missPassthrough missPolicy = iota
	// missDefault writes defaultValue, so the gap is visible in the data.
	missDefault
	// missFail returns an error, so the message follows the normal retry and
	// dead-letter path instead of being quietly degraded.
	missFail
)

func (p missPolicy) String() string {
	switch p {
	case missDefault:
		return "default"
	case missFail:
		return "fail"
	default:
		return "passthrough"
	}
}

// resolveMissPolicy reads the onMiss setting, falling back to behaviour that
// cannot surprise an existing pipeline: a configured defaultValue implies the
// author wanted misses filled in, and anything else stays passthrough.
//
// An unrecognised value falls back rather than erroring, because refusing to
// start a workflow over a typo in an optional field is worse than the typo.
func resolveMissPolicy(config map[string]any, hasDefault bool) missPolicy {
	switch strings.ToLower(strings.TrimSpace(core.GetConfigString(config, "onMiss"))) {
	case "fail":
		return missFail
	case "default":
		return missDefault
	case "passthrough":
		return missPassthrough
	}
	if hasDefault {
		return missDefault
	}
	return missPassthrough
}

// applyMissPolicy carries out the configured decision for a lookup that
// produced no value, and counts the miss either way so silent degradation shows
// up as a number even when the pipeline is configured to continue.
//
// It returns the error to propagate, or nil to continue.
func applyMissPolicy(msg interface{ SetData(string, any) }, p missPolicy, targetField, defaultValue string, cause error) error {
	LookupMisses.Add(1)
	switch p {
	case missFail:
		return cause
	case missDefault:
		if defaultValue != "" && targetField != "" {
			msg.SetData(targetField, defaultValue)
		}
		return nil
	default:
		return nil
	}
}

// missError describes a table lookup that produced nothing, naming the table
// and key path so an operator can tell which of several lookups in a workflow
// failed.
func missError(table, keyField string, keyVal any) error {
	if keyField == "" {
		return errors.New("db_lookup: this step has nothing to look up by; set its Key Field, a Where Clause or a SQL query")
	}
	if keyVal == nil {
		return fmt.Errorf("db_lookup: no value for key path %q against %s (the path resolved to nothing on this message)", keyField, tableName(table))
	}
	return fmt.Errorf("db_lookup: no row in %s for key path %q = %v", tableName(table), keyField, keyVal)
}

// tableName is table as an error names it. A MongoDB lookup may leave it empty
// and read the collection its source is set to.
func tableName(table string) string {
	if table == "" {
		return "the source's own collection"
	}
	return fmt.Sprintf("table %q", table)
}

// lookupAsked is what a lookup went to the database with, kept to describe it
// if nothing comes back. Only one of the three ways of asking decides the row:
// a query, a where clause, or a key.
//
// Every miss used to be described as the third. A query has neither a key field
// nor a table, so its miss read `no value for key path "" against table ""`,
// blaming a path nobody configured for a query that ran and matched no row.
type lookupAsked struct {
	queryTemplate string
	whereClause   string
	table         string
	keyField      string
	keyVal        any
}

// noRow describes a lookup the database answered with no row.
//
// It names the tokens and never the statement or the values bound to it: a
// query can carry a resolved secret, and the values are already on the message
// the run shows.
func (a lookupAsked) noRow(msg hermod.Message) error {
	switch {
	case a.queryTemplate != "":
		return fmt.Errorf("db_lookup: the query returned no row%s", tokenNote(a.queryTemplate, emptyQueryTokens(a.queryTemplate, msg)))
	case a.whereClause != "":
		return fmt.Errorf("db_lookup: no row in %s matches the Where Clause%s", tableName(a.table),
			tokenNote(a.whereClause, evaluator.EmptyTokens(msg, a.whereClause)))
	default:
		return missError(a.table, a.keyField, a.keyVal)
	}
}

// tokenNote says whether the message is why nothing matched: a token that is
// empty almost always is, and when none is, the row is not in the database.
func tokenNote(text string, empty []string) string {
	switch {
	case len(empty) == 1:
		return fmt.Sprintf(": %s is empty on this message, so there was nothing to match", empty[0])
	case len(empty) > 1:
		return fmt.Sprintf(": %s are empty on this message, so there was nothing to match", strings.Join(empty, ", "))
	case strings.Contains(text, "{{"):
		return ": all of its {{ }} values were filled in from this message, so the database has no row that matches them"
	default:
		return ""
	}
}

// emptyQueryTokens lists the query's tokens that hold nothing on msg. It reads
// them through the walk that binds them, which strips a `source.` prefix and
// takes quoted literals as written, so it cannot call a bound token empty.
func emptyQueryTokens(queryTemplate string, msg hermod.Message) []string {
	resolve := evaluator.MessageResolver(msg)
	var empty []string
	sqlutil.ParameterizeTemplateWith("", queryTemplate, func(path string) any {
		v := resolve(path)
		token := "{{" + path + "}}"
		if (v == nil || v == "") && !slices.Contains(empty, token) {
			empty = append(empty, token)
		}
		return v
	})
	return empty
}

// emptyColumnError is a lookup that found its row and got nothing from the
// column it was asked for. It is a miss, not a failed query, and is kept apart
// from "no row" because the fix is different.
type emptyColumnError struct {
	column string
	// returned is false when the row has no such column at all.
	returned bool
}

func (e *emptyColumnError) Error() string {
	if !e.returned {
		return fmt.Sprintf("db_lookup: the lookup found a row, but it has no %q column; Value Column(s) must name a column the lookup returns", e.column)
	}
	return fmt.Sprintf("db_lookup: the lookup found a row, but its %q column is NULL", e.column)
}

// columnValue reads one column of a row, matching its name whatever the case
// when it is not there as written. Nothing in it is an *emptyColumnError.
func columnValue(row map[string]any, column string) (any, error) {
	val, ok := row[column]
	if !ok {
		for k, v := range row {
			if strings.EqualFold(k, column) {
				val, ok = v, true
				break
			}
		}
	}
	if val == nil {
		return nil, &emptyColumnError{column: column, returned: ok}
	}
	return val, nil
}
