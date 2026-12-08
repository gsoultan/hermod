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
	"maps"
	"slices"
	"sync"

	"github.com/gsoultan/hermod/internal/storage"
)

// fakeVault keeps each vhost's own secrets, as storage.VHostSecretStore does,
// and can be told to fail a named operation once.
type fakeVault struct {
	mu     sync.Mutex
	values map[string]map[string]string
	failOn map[string]error
	puts   []storage.VHostSecret
}

func newFakeVault(values map[string]map[string]string) *fakeVault {
	v := &fakeVault{values: map[string]map[string]string{}, failOn: map[string]error{}}
	for vhost, names := range values {
		v.values[vhost] = maps.Clone(names)
	}
	return v
}

func (v *fakeVault) fail(op string) error {
	if err, ok := v.failOn[op]; ok {
		delete(v.failOn, op)
		return err
	}
	return nil
}

func (v *fakeVault) GetVHostSecret(_ context.Context, vhost, name string) (storage.VHostSecret, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.fail("Get"); err != nil {
		return storage.VHostSecret{}, err
	}
	val, ok := v.values[vhost][name]
	if !ok {
		return storage.VHostSecret{}, storage.ErrNotFound
	}
	return storage.VHostSecret{VHost: vhost, Name: name, Value: val}, nil
}

func (v *fakeVault) PutVHostSecret(_ context.Context, s storage.VHostSecret) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.fail("Put"); err != nil {
		return err
	}
	if v.values[s.VHost] == nil {
		v.values[s.VHost] = map[string]string{}
	}
	v.values[s.VHost][s.Name] = s.Value
	v.puts = append(v.puts, s)
	return nil
}

func (v *fakeVault) DeleteVHostSecret(_ context.Context, vhost, name string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.fail("Delete"); err != nil {
		return err
	}
	if _, ok := v.values[vhost][name]; !ok {
		return storage.ErrNotFound
	}
	delete(v.values[vhost], name)
	return nil
}

func (v *fakeVault) inAcademic(name string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	_, ok := v.values["academic"][name]
	return ok
}

func (v *fakeVault) names(vhost string) []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Sorted(maps.Keys(v.values[vhost]))
}

// modelStore is fakeStore with ML models, which name a token secret of their
// vhost.
type modelStore struct {
	*fakeStore
	models map[string][]storage.MLModel
	err    error
}

func (m *modelStore) ListMLModels(_ context.Context, vhost string) ([]storage.MLModel, error) {
	return m.models[vhost], m.err
}
