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
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/llm/connections"
)

func sampleAISettings(vhost string) storage.AISettings {
	return storage.AISettings{VHost: vhost, UpdatedBy: "ada", Settings: connections.Settings{
		Residency: connections.Policy{Restricted: true, Regions: []string{"eu-*"}},
		Connections: []connections.Connection{{
			Name: "main", Provider: "bedrock", Region: "eu-central-1", APIKey: "{{secret.BEDROCK}}", Model: "amazon.nova-lite-v1:0",
			MaxConcurrency: 4, UpdatedBy: "ada",
		}},
	}}
}

func TestAISettingsRoundTripAndStayInTheirVHost(t *testing.T) {
	st := newRotationStorage(t)
	ctx := t.Context()
	if _, err := st.GetAISettings(ctx, "tenant-a"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("a vhost with no settings: err = %v, want ErrNotFound", err)
	}
	if err := st.PutAISettings(ctx, sampleAISettings("tenant-a")); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetAISettings(ctx, "tenant-a")
	if err != nil {
		t.Fatal(err)
	}
	c, ok := got.Find("main")
	if !ok || c.Region != "eu-central-1" || c.MaxConcurrency != 4 || !got.Residency.Restricted ||
		len(got.Residency.Regions) != 1 || got.Revision != 1 || got.UpdatedBy != "ada" || got.UpdatedAt.IsZero() {
		t.Fatalf("round trip lost fields: %+v", got)
	}
	if _, err := st.GetAISettings(ctx, "tenant-b"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("another vhost read tenant-a's settings: err = %v", err)
	}
	if err := st.DeleteAISettings(ctx, "tenant-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetAISettings(ctx, "tenant-a"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("after deleting: err = %v", err)
	}
}

// Two people saving from the same revision: one wins and the other is told,
// on the first save and on every later one.
func TestPutAISettingsRefusesAStaleRevision(t *testing.T) {
	st := newRotationStorage(t)
	ctx := t.Context()
	for revision := range int64(2) {
		var saved, conflicts atomic.Int32
		var wg sync.WaitGroup
		for range 5 {
			wg.Go(func() {
				s := sampleAISettings("tenant-a")
				s.Revision = revision
				switch err := st.PutAISettings(ctx, s); {
				case err == nil:
					saved.Add(1)
				case errors.Is(err, storage.ErrAISettingsConflict):
					conflicts.Add(1)
				default:
					t.Errorf("PutAISettings: %v", err)
				}
			})
		}
		wg.Wait()
		if saved.Load() != 1 || conflicts.Load() != 4 {
			t.Fatalf("from revision %d: %d saved and %d were told, want 1 and 4", revision, saved.Load(), conflicts.Load())
		}
	}
}

func TestPutAISettingsRefusesAKey(t *testing.T) {
	st := newRotationStorage(t)
	s := sampleAISettings("v")
	s.Connections[0].APIKey = "the-key-itself"
	if err := st.PutAISettings(t.Context(), s); err == nil {
		t.Fatal("a plaintext key was saved")
	}
}
