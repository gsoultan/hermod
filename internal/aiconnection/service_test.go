// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package aiconnection

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/llm/connections"
)

// memStore holds settings as a database does: saves name a revision.
type memStore struct {
	mu    sync.Mutex
	rows  map[string]storage.AISettings
	err   error
	reads atomic.Int32
}

func (m *memStore) GetAISettings(_ context.Context, vhost string) (storage.AISettings, error) {
	m.reads.Add(1)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return storage.AISettings{}, m.err
	}
	s, ok := m.rows[vhost]
	if !ok {
		return storage.AISettings{}, storage.ErrNotFound
	}
	s.Connections = slices.Clone(s.Connections)
	return s, nil
}

func (m *memStore) PutAISettings(_ context.Context, s storage.AISettings) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rows[s.VHost].Revision != s.Revision {
		return storage.ErrAISettingsConflict
	}
	s.Revision++
	if m.rows == nil {
		m.rows = map[string]storage.AISettings{}
	}
	m.rows[s.VHost] = s
	return nil
}

func (m *memStore) DeleteAISettings(context.Context, string) error { return nil }

func add(name string) func(*connections.Settings) error {
	return func(s *connections.Settings) error {
		s.Connections = append(s.Connections, connections.Connection{Name: name, Provider: "ollama"})
		return nil
	}
}

func TestSettingsAreCachedUntilTheyAreSaved(t *testing.T) {
	st := &memStore{}
	svc := NewService(func() any { return st })
	now := time.Now()
	svc.now = func() time.Time { return now }
	for range 3 {
		if s, err := svc.AISettings(t.Context(), ""); err != nil || len(s.Connections) != 0 {
			t.Fatalf("a vhost with none: %+v, %v", s, err)
		}
	}
	if n := st.reads.Load(); n != 1 {
		t.Fatalf("storage was read %d times for three calls", n)
	}
	if _, err := svc.Update(t.Context(), "", "ada", add("main")); err != nil {
		t.Fatal(err)
	}
	// An empty vhost is the default one, and a save here applies at once.
	if s, err := svc.AISettings(t.Context(), "default"); err != nil || len(s.Connections) != 1 {
		t.Fatalf("after a save: %+v, %v", s, err)
	}
	// A save on another replica applies when the cache expires.
	if _, err := NewService(func() any { return st }).Update(t.Context(), "default", "bob", add("second")); err != nil {
		t.Fatal(err)
	}
	now = now.Add(cacheTTL + time.Second)
	if s, _ := svc.AISettings(t.Context(), "default"); len(s.Connections) != 2 {
		t.Fatalf("another replica's save never applied: %+v", s)
	}
}

func TestSettingsThatCannotBeReadAreAnError(t *testing.T) {
	svc := NewService(func() any { return &memStore{err: errors.New("down")} })
	if _, err := svc.AISettings(t.Context(), "v"); err == nil {
		t.Fatal("an unreadable rule was read as no rule")
	}
	// A backend that cannot hold any has none.
	if _, err := NewService(func() any { return struct{}{} }).AISettings(t.Context(), "v"); err != nil {
		t.Fatalf("a backend without AI settings: %v", err)
	}
}

func TestConcurrentUpdatesAreAllKept(t *testing.T) {
	st := &memStore{}
	svc := NewService(func() any { return st })
	var wg sync.WaitGroup
	for _, name := range []string{"a", "b", "c"} {
		wg.Go(func() {
			if _, err := svc.Update(t.Context(), "v", "ada", add(name)); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		})
	}
	wg.Wait()
	if n := len(st.rows["v"].Connections); n != 3 {
		t.Fatalf("%d of 3 connections were kept", n)
	}
}

func node(id, kind string, config map[string]any) storage.WorkflowNode {
	config["transType"] = kind
	return storage.WorkflowNode{ID: id, Type: "transformation", Config: config}
}

func TestUsesFindsEveryPlaceAStepNamesAConnection(t *testing.T) {
	wf := storage.Workflow{ID: "w", Nodes: []storage.WorkflowNode{
		node("1", "ai_prompt", map[string]any{"connection": "a", "fallbackConnection": "b"}),
		node("2", "ai_agent", map[string]any{"connection": "a", "tools": []any{
			map[string]any{"kind": "ai_retrieve", "config": map[string]any{"connection": "c"}},
		}}),
		node("3", "ai_agent", map[string]any{"tools": `[{"kind":"ai_retrieve","config":{"connection":"d"}}]`}),
		{ID: "4", Type: "ai_classify", Config: map[string]any{"connection": "e"}},
		node("5", "http_request", map[string]any{"connection": "not an AI step"}),
		{ID: "6", Type: "browser_robot", Config: map[string]any{"mode": "goal", "connection": "f"}},
		{ID: "7", Type: "browser_robot", Config: map[string]any{"mode": "steps", "connection": "left from goal mode, asks no model"}},
	}}
	if got, want := Uses(wf), []string{"a", "b", "c", "d", "e", "f"}; !slices.Equal(got, want) {
		t.Fatalf("Uses = %v, want %v", got, want)
	}
}

func TestCheckWorkflow(t *testing.T) {
	s := connections.Settings{
		Residency: connections.Policy{Restricted: true},
		Connections: []connections.Connection{
			{Name: "here", Provider: "ollama", Model: "m"},
			{Name: "hosted", Provider: "openai", APIKey: "{{secret.K}}"},
		},
	}
	cases := []struct {
		name, want string
		config     map[string]any
	}{
		{"an allowed connection", "", map[string]any{"connection": "here"}},
		{"a missing one", "no saved AI connection", map[string]any{"connection": "gone"}},
		{"one the rule refuses", "data residency", map[string]any{"connection": "hosted"}},
		{"a fallback the rule refuses", "data residency", map[string]any{"connection": "here", "fallbackConnection": "hosted"}},
		{"a model that leaves", "data residency", map[string]any{"connection": "here", "model": "x:cloud"}},
		{"an inline provider", "data residency", map[string]any{"provider": "gemini"}},
		{"an address only known at run time", "", map[string]any{"provider": "openai_compatible", "baseUrl": "{{secret.URL}}"}},
	}
	for _, c := range cases {
		problems := CheckWorkflow(s, storage.Workflow{Nodes: []storage.WorkflowNode{node("n", "ai_prompt", c.config)}})
		switch {
		case c.want == "" && len(problems) > 0:
			t.Errorf("%s: %+v", c.name, problems)
		case c.want != "" && (len(problems) != 1 || !strings.Contains(problems[0].Message, c.want) || problems[0].NodeID != "n"):
			t.Errorf("%s: %+v, want one about %q", c.name, problems, c.want)
		}
	}
}
