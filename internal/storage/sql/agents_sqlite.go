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

	liteagent "github.com/gsoultan/hermod/internal/storage/sql/stormgen/lite/agent"
	"github.com/gsoultan/storm/v2/runtime"
)

// liteAgents is the agents table on SQLite, through stormgen/lite.
type liteAgents struct{ ex runtime.Executor }

var _ agentTable = liteAgents{}

func (t liteAgents) insert(ctx context.Context, r agentRecord) error {
	row := liteagent.Row(r)
	return liteagent.Insert(ctx, t.ex, &row)
}

func (t liteAgents) get(ctx context.Context, id string) (agentRecord, bool, error) {
	row, ok, err := liteagent.New().Where(liteagent.ID.Eq(id)).One(ctx, t.ex)
	return agentRecord(row), ok, err
}

func (t liteAgents) list(ctx context.Context, vhost string) ([]agentRecord, error) {
	q := liteagent.New().Limit(everyRow)
	if vhost == "" {
		q = q.Order(liteagent.Vhost.Asc(), liteagent.Name.Asc(), liteagent.ID.Asc())
	} else {
		q = q.Where(liteagent.Vhost.Eq(vhost)).Order(liteagent.Name.Asc(), liteagent.ID.Asc())
	}
	var out []agentRecord
	err := q.Each(ctx, t.ex, func(r liteagent.Row) error {
		out = append(out, agentRecord(r))
		return nil
	})
	return out, err
}

func (t liteAgents) updateDevices(ctx context.Context, id, name, devices string, now time.Time) error {
	m := liteagent.MutateKey(id)
	m.SetName(name)
	m.SetDevices(devices)
	m.SetUpdatedAt(now)
	return noRow(m.Update(ctx, t.ex))
}

func (t liteAgents) updateStatus(ctx context.Context, id, status string) error {
	m := liteagent.MutateKey(id)
	m.SetStatus(status)
	return noRow(m.Update(ctx, t.ex))
}

func (t liteAgents) updateToken(ctx context.Context, id, tokenHash string, now time.Time) error {
	m := liteagent.MutateKey(id)
	m.SetTokenHash(tokenHash)
	m.SetUpdatedAt(now)
	return noRow(m.Update(ctx, t.ex))
}

func (t liteAgents) delete(ctx context.Context, id string) error {
	return noRow(liteagent.Delete(ctx, t.ex, id))
}

func (t liteAgents) deleteVHost(ctx context.Context, vhost string) error {
	_, err := liteagent.New().Where(liteagent.Vhost.Eq(vhost)).DeleteAll(ctx, t.ex)
	return err
}
