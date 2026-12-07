// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package vhostmove

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sync"

	"github.com/gsoultan/hermod/internal/storage"
)

// fakeStore keeps connections and workflows in maps and can be told to fail a
// named operation once, to prove what a failure part-way leaves behind.
type fakeStore struct {
	mu        sync.Mutex
	sources   map[string]storage.Source
	sinks     map[string]storage.Sink
	workflows map[string]storage.Workflow
	failOn    map[string]error
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		sources:   map[string]storage.Source{},
		sinks:     map[string]storage.Sink{},
		workflows: map[string]storage.Workflow{},
		failOn:    map[string]error{},
	}
}

func (f *fakeStore) addSource(s storage.Source)     { f.sources[s.ID] = s }
func (f *fakeStore) addSink(s storage.Sink)         { f.sinks[s.ID] = s }
func (f *fakeStore) addWorkflow(w storage.Workflow) { f.workflows[w.ID] = w }

func (f *fakeStore) fail(op string) error {
	if err, ok := f.failOn[op]; ok {
		delete(f.failOn, op)
		return err
	}
	return nil
}

func (f *fakeStore) ListWorkflows(_ context.Context, _ storage.CommonFilter) ([]storage.Workflow, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail("ListWorkflows"); err != nil {
		return nil, 0, err
	}
	out := slices.Collect(maps.Values(f.workflows))
	return out, len(out), nil
}

func (f *fakeStore) ListSources(_ context.Context, _ storage.CommonFilter) ([]storage.Source, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Collect(maps.Values(f.sources))
	return out, len(out), nil
}

func (f *fakeStore) ListSinks(_ context.Context, _ storage.CommonFilter) ([]storage.Sink, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Collect(maps.Values(f.sinks))
	return out, len(out), nil
}

func (f *fakeStore) GetSource(_ context.Context, id string) (storage.Source, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sources[id]
	if !ok {
		return s, storage.ErrNotFound
	}
	return s, nil
}

func (f *fakeStore) GetSink(_ context.Context, id string) (storage.Sink, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sinks[id]
	if !ok {
		return s, storage.ErrNotFound
	}
	return s, nil
}

func (f *fakeStore) CreateSource(_ context.Context, s storage.Source) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail("CreateSource"); err != nil {
		return err
	}
	for _, o := range f.sources {
		if o.Name == s.Name {
			return errors.New("UNIQUE constraint failed: sources.name")
		}
	}
	f.sources[s.ID] = s
	return nil
}

func (f *fakeStore) CreateSink(_ context.Context, s storage.Sink) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail("CreateSink"); err != nil {
		return err
	}
	for _, o := range f.sinks {
		if o.Name == s.Name {
			return errors.New("UNIQUE constraint failed: sinks.name")
		}
	}
	f.sinks[s.ID] = s
	return nil
}

func (f *fakeStore) UpdateSource(_ context.Context, s storage.Source) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail("UpdateSource"); err != nil {
		return err
	}
	f.sources[s.ID] = s
	return nil
}

func (f *fakeStore) UpdateSink(_ context.Context, s storage.Sink) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail("UpdateSink"); err != nil {
		return err
	}
	f.sinks[s.ID] = s
	return nil
}

func (f *fakeStore) DeleteSource(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail("DeleteSource"); err != nil {
		return err
	}
	delete(f.sources, id)
	return nil
}

func (f *fakeStore) DeleteSink(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail("DeleteSink"); err != nil {
		return err
	}
	delete(f.sinks, id)
	return nil
}

// fakeSecrets resolves {{secret.NAME}} from values[vhost] and reports a
// missing name as an error, as the registry does.
type fakeSecrets struct {
	values    map[string]map[string]string
	stepError error
	stepVHost *string
}

var refPattern = regexp.MustCompile(`\{\{secret\.([A-Za-z0-9_]+)\}\}`)

func (f fakeSecrets) ResolveSecrets(_ context.Context, vhost string, cfg map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(cfg))
	for k, v := range cfg {
		var missing error
		out[k] = refPattern.ReplaceAllStringFunc(v, func(m string) string {
			name := refPattern.FindStringSubmatch(m)[1]
			val, ok := f.values[vhost][name]
			if !ok {
				missing = fmt.Errorf("unresolved reference(s): secret %q", name)
			}
			return val
		})
		if missing != nil {
			return nil, fmt.Errorf("config %q: %w", k, missing)
		}
	}
	return out, nil
}

func (f fakeSecrets) CheckStepSecrets(_ context.Context, wf storage.Workflow) error {
	if f.stepVHost != nil {
		*f.stepVHost = wf.VHost
	}
	return f.stepError
}
