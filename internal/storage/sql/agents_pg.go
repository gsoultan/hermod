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
	"time"

	pgagent "github.com/gsoultan/hermod/internal/storage/sql/stormgen/pg/agent"
	"github.com/gsoultan/storm/v2/runtime"
)

// pgAgents is the agents table on PostgreSQL, through stormgen/pg.
type pgAgents struct{ ex runtime.Executor }

var _ agentTable = pgAgents{}

func (t pgAgents) insert(ctx context.Context, r agentRecord) error {
	row := pgagent.Row(r)
	return pgagent.Insert(ctx, t.ex, &row)
}

func (t pgAgents) get(ctx context.Context, id string) (agentRecord, bool, error) {
	row, ok, err := pgagent.New().Where(pgagent.ID.Eq(id)).One(ctx, t.ex)
	return agentRecord(row), ok, err
}

func (t pgAgents) list(ctx context.Context, vhost string) ([]agentRecord, error) {
	q := pgagent.New().Limit(everyRow)
	if vhost == "" {
		q = q.Order(pgagent.Vhost.Asc(), pgagent.Name.Asc(), pgagent.ID.Asc())
	} else {
		q = q.Where(pgagent.Vhost.Eq(vhost)).Order(pgagent.Name.Asc(), pgagent.ID.Asc())
	}
	var out []agentRecord
	err := q.Each(ctx, t.ex, func(r pgagent.Row) error {
		out = append(out, agentRecord(r))
		return nil
	})
	return out, err
}

func (t pgAgents) updateDevices(ctx context.Context, id, name, devices string, now time.Time) error {
	m := pgagent.MutateKey(id)
	m.SetName(name)
	m.SetDevices(devices)
	m.SetUpdatedAt(now)
	return noRow(m.Update(ctx, t.ex))
}

func (t pgAgents) updateStatus(ctx context.Context, id, status string) error {
	m := pgagent.MutateKey(id)
	m.SetStatus(status)
	return noRow(m.Update(ctx, t.ex))
}

func (t pgAgents) updateToken(ctx context.Context, id, tokenHash string, now time.Time) error {
	m := pgagent.MutateKey(id)
	m.SetTokenHash(tokenHash)
	m.SetUpdatedAt(now)
	return noRow(m.Update(ctx, t.ex))
}

func (t pgAgents) delete(ctx context.Context, id string) error {
	return noRow(pgagent.Delete(ctx, t.ex, id))
}

func (t pgAgents) deleteVHost(ctx context.Context, vhost string) error {
	_, err := pgagent.New().Where(pgagent.Vhost.Eq(vhost)).DeleteAll(ctx, t.ex)
	return err
}
