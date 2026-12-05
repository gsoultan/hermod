// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package sql

import (
	"context"
	"errors"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/storm/v2/runtime"
)

// agentTable is the agents table on one engine, over that engine's generated
// storm package. Each method is one statement; the encoding, validation and
// error wording live in agents.go, once for every engine.
//
// It exists because storm generates one package per dialect and Hermod
// chooses the dialect at start-up: the generated packages have the same
// methods but different types, so each engine needs these few lines once.
type agentTable interface {
	insert(ctx context.Context, r agentRecord) error
	get(ctx context.Context, id string) (agentRecord, bool, error)
	// list returns one vhost's agents by name, then id; every agent, by
	// vhost, name and id, when vhost is empty.
	list(ctx context.Context, vhost string) ([]agentRecord, error)
	updateDevices(ctx context.Context, id, name, devices string, now time.Time) error
	updateStatus(ctx context.Context, id, status string) error
	updateToken(ctx context.Context, id, tokenHash string, now time.Time) error
	delete(ctx context.Context, id string) error
	deleteVHost(ctx context.Context, vhost string) error
}

// agentRecord is a row of the agents table as every generated package spells
// it. It has the same fields, in the same order and of the same types, as
// each generated agent.Row, so a row converts to and from it with a plain
// type conversion; a generated package that drifted from it stops compiling.
type agentRecord struct {
	ID        string
	Vhost     runtime.Null[string]
	Name      runtime.Null[string]
	TokenHash runtime.Null[string]
	Devices   runtime.Null[string]
	Status    runtime.Null[string]
	CreatedBy runtime.Null[string]
	CreatedAt runtime.Null[time.Time]
	UpdatedAt runtime.Null[time.Time]
}

// noRow turns storm's "the statement touched no row" into the storage
// package's ErrNotFound, which is what every caller checks for.
func noRow(err error) error {
	if errors.Is(err, runtime.ErrNoRow) {
		return storage.ErrNotFound
	}
	return err
}

// everyRow is the limit of a read that must return all its rows. A generated
// query is capped at 1000 rows unless told otherwise, and the agent lists
// never were.
const everyRow = int64(1<<63 - 1)

func present(s string) runtime.Null[string] { return runtime.Null[string]{V: s, Valid: true} }

func presentTime(t time.Time) runtime.Null[time.Time] {
	return runtime.Null[time.Time]{V: t, Valid: true}
}
