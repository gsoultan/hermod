// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package aiconnection reads and saves a vhost's AI connections and its data
// residency rule, and says which workflows they touch.
//
// Service answers the AI steps through genai.SetConnections. The settings are
// kept in the metadata store; a worker without a database asks the control
// plane (Remote). They are read on every AI call, so they are cached for a
// few seconds.
package aiconnection

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/llm/connections"
)

// DefaultVHost is the vhost of a workflow that names none.
const DefaultVHost = "default"

// cacheTTL is how long a change saved on another replica can take to apply
// here. A save on this one applies at once.
const cacheTTL = 5 * time.Second

// saveAttempts bounds how often a save is made again on top of somebody
// else's.
const saveAttempts = 5

// Remote is a worker's storage, which reaches the settings through the
// control plane's API rather than a database.
type Remote interface {
	AISettings(ctx context.Context, vhost string) (connections.Settings, error)
}

type cached struct {
	settings connections.Settings
	expires  time.Time
}

// Service reads and saves the vhosts' AI settings.
type Service struct {
	store func() any
	now   func() time.Time

	mu    sync.Mutex
	cache map[string]cached
}

// NewService reads from whatever store returns at the time of each call,
// since the registry's store can be replaced while it runs.
func NewService(store func() any) *Service {
	return &Service{store: store, now: time.Now, cache: map[string]cached{}}
}

func normalise(vhost string) string {
	if vhost == "" {
		return DefaultVHost
	}
	return vhost
}

// AISettings implements genai.Connections. The caller must not change what it
// returns. A vhost that has saved nothing, and a backend that cannot hold
// any, have no connections and no rule.
func (s *Service) AISettings(ctx context.Context, vhost string) (connections.Settings, error) {
	vhost = normalise(vhost)
	now := s.now()
	s.mu.Lock()
	c, ok := s.cache[vhost]
	s.mu.Unlock()
	if ok && now.Before(c.expires) {
		return c.settings, nil
	}
	var settings connections.Settings
	switch st := s.store().(type) {
	case storage.AISettingsStore:
		a, err := load(ctx, st, vhost)
		if err != nil {
			return connections.Settings{}, err
		}
		settings = a.Settings
	case Remote:
		var err error
		if settings, err = st.AISettings(ctx, vhost); err != nil {
			return connections.Settings{}, err
		}
	default:
		return connections.Settings{}, nil
	}
	s.mu.Lock()
	s.cache[vhost] = cached{settings: settings, expires: now.Add(cacheTTL)}
	s.mu.Unlock()
	return settings, nil
}

// load reads a vhost's settings; one that has saved none has empty ones.
func load(ctx context.Context, st storage.AISettingsStore, vhost string) (storage.AISettings, error) {
	a, err := st.GetAISettings(ctx, vhost)
	if errors.Is(err, storage.ErrNotFound) {
		return storage.AISettings{VHost: vhost}, nil
	}
	return a, err
}

// Load reads a vhost's settings from storage, past the cache.
func (s *Service) Load(ctx context.Context, vhost string) (storage.AISettings, error) {
	st, ok := s.store().(storage.AISettingsStore)
	if !ok {
		return storage.AISettings{}, storage.ErrAISettingsUnsupported
	}
	return load(ctx, st, normalise(vhost))
}

// Update applies change to a vhost's settings and saves them. When somebody
// else saves in between, change is applied again to what they saved, so it
// must decide from the settings it is given. An error from change saves
// nothing and is returned as it is.
func (s *Service) Update(ctx context.Context, vhost, by string, change func(*connections.Settings) error) (storage.AISettings, error) {
	st, ok := s.store().(storage.AISettingsStore)
	if !ok {
		return storage.AISettings{}, storage.ErrAISettingsUnsupported
	}
	vhost = normalise(vhost)
	var err error
	for range saveAttempts {
		var a storage.AISettings
		if a, err = load(ctx, st, vhost); err != nil {
			return storage.AISettings{}, err
		}
		if err = change(&a.Settings); err != nil {
			return storage.AISettings{}, err
		}
		a.UpdatedBy = by
		err = st.PutAISettings(ctx, a)
		if err == nil {
			s.Invalidate(vhost)
			return load(ctx, st, vhost)
		}
		if !errors.Is(err, storage.ErrAISettingsConflict) {
			return storage.AISettings{}, err
		}
	}
	return storage.AISettings{}, err
}

// Invalidate drops this replica's cached settings for vhost.
func (s *Service) Invalidate(vhost string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cache, normalise(vhost))
}
