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
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
)

// The agents table is read and written through storm's generated code; see
// storm.go for how the engine's package is chosen and agents_table.go for
// the per-engine statements. What is here is the same on every engine.

// agents returns the agents table on this store's engine.
func (s *sqlStorage) agents(ctx context.Context) (agentTable, error) {
	t, err := s.stormTables(ctx)
	if err != nil {
		return nil, err
	}
	if t.agents == nil {
		return nil, storage.ErrAgentsUnsupported
	}
	return t.agents, nil
}

func (s *sqlStorage) CreateAgent(ctx context.Context, a storage.Agent) error {
	if err := storage.ValidateAgent(a); err != nil {
		return err
	}
	devices, status, err := encodeAgent(a.Devices, a.Status)
	if err != nil {
		return err
	}
	t, err := s.agents(ctx)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if err := t.insert(ctx, agentRecord{
		ID: a.ID, Vhost: present(a.VHost), Name: present(a.Name), TokenHash: present(a.TokenHash),
		Devices: present(devices), Status: present(status), CreatedBy: present(a.CreatedBy),
		CreatedAt: presentTime(now), UpdatedAt: presentTime(now),
	}); err != nil {
		return fmt.Errorf("saving agent %q: %w", a.Name, err)
	}
	return nil
}

func encodeAgent(devices []storage.AgentDevice, status storage.AgentStatus) (string, string, error) {
	d, err := json.Marshal(storage.SealAgentDevices(devices))
	if err != nil {
		return "", "", fmt.Errorf("encoding the agent's devices: %w", err)
	}
	st, err := json.Marshal(status)
	if err != nil {
		return "", "", fmt.Errorf("encoding the agent's status: %w", err)
	}
	return string(d), string(st), nil
}

// agent decodes a row. A NULL column reads as its zero value, as it did
// when the row was scanned into sql.NullString.
func (r agentRecord) agent() (storage.Agent, error) {
	a := storage.Agent{
		ID: r.ID, VHost: r.Vhost.V, Name: r.Name.V, TokenHash: r.TokenHash.V,
		CreatedBy: r.CreatedBy.V, CreatedAt: r.CreatedAt.V, UpdatedAt: r.UpdatedAt.V,
	}
	if r.Devices.V != "" {
		if err := json.Unmarshal([]byte(r.Devices.V), &a.Devices); err != nil {
			return storage.Agent{}, fmt.Errorf("the devices of agent %q are unreadable: %w", a.ID, err)
		}
		a.Devices = storage.OpenAgentDevices(a.Devices)
	}
	if r.Status.V != "" {
		if err := json.Unmarshal([]byte(r.Status.V), &a.Status); err != nil {
			return storage.Agent{}, fmt.Errorf("the status of agent %q is unreadable: %w", a.ID, err)
		}
	}
	return a, nil
}

func (s *sqlStorage) GetAgent(ctx context.Context, id string) (storage.Agent, error) {
	t, err := s.agents(ctx)
	if err != nil {
		return storage.Agent{}, err
	}
	r, ok, err := t.get(ctx, id)
	if err != nil {
		return storage.Agent{}, fmt.Errorf("reading agent %q: %w", id, err)
	}
	if !ok {
		return storage.Agent{}, storage.ErrNotFound
	}
	return r.agent()
}

func (s *sqlStorage) ListAgents(ctx context.Context, vhost string) ([]storage.Agent, error) {
	t, err := s.agents(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := t.list(ctx, vhost)
	if err != nil {
		return nil, fmt.Errorf("listing agents: %w", err)
	}
	out := make([]storage.Agent, 0, len(rows))
	for _, r := range rows {
		a, err := r.agent()
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func (s *sqlStorage) UpdateAgentDevices(ctx context.Context, id, name string, devices []storage.AgentDevice) error {
	current, err := s.GetAgent(ctx, id)
	if err != nil {
		return err
	}
	current.Name, current.Devices = name, devices
	if err := storage.ValidateAgent(current); err != nil {
		return err
	}
	raw, err := json.Marshal(storage.SealAgentDevices(devices))
	if err != nil {
		return fmt.Errorf("encoding the devices of agent %q: %w", id, err)
	}
	return s.updateAgent(ctx, id, "devices", func(t agentTable) error {
		return t.updateDevices(ctx, id, name, string(raw), time.Now().UTC())
	})
}

func (s *sqlStorage) UpdateAgentStatus(ctx context.Context, id string, status storage.AgentStatus) error {
	raw, err := json.Marshal(status)
	if err != nil {
		return fmt.Errorf("encoding the status of agent %q: %w", id, err)
	}
	return s.updateAgent(ctx, id, "status", func(t agentTable) error {
		return t.updateStatus(ctx, id, string(raw))
	})
}

func (s *sqlStorage) UpdateAgentToken(ctx context.Context, id, tokenHash string) error {
	return s.updateAgent(ctx, id, "token", func(t agentTable) error {
		return t.updateToken(ctx, id, tokenHash, time.Now().UTC())
	})
}

func (s *sqlStorage) DeleteAgent(ctx context.Context, id string) error {
	return s.updateAgent(ctx, id, "row", func(t agentTable) error { return t.delete(ctx, id) })
}

// updateAgent runs one change to one agent's row. ErrNotFound, when there was
// no row to change, is returned as it is, for callers to test for.
func (s *sqlStorage) updateAgent(ctx context.Context, id, what string, change func(agentTable) error) error {
	t, err := s.agents(ctx)
	if err != nil {
		return err
	}
	err = change(t)
	if errors.Is(err, storage.ErrNotFound) {
		return err
	}
	if err != nil {
		return fmt.Errorf("saving the %s of agent %q: %w", what, id, err)
	}
	return nil
}

func (s *sqlStorage) DeleteAgents(ctx context.Context, vhost string) error {
	t, err := s.agents(ctx)
	if err != nil {
		return err
	}
	if err := t.deleteVHost(ctx, vhost); err != nil {
		return fmt.Errorf("deleting the agents of vhost %q: %w", vhost, err)
	}
	return nil
}
