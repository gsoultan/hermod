// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

//go:build integration
// +build integration

package mongodb

import (
	"errors"
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/llm/connections"
)

// The same contract the SQL store keeps (internal/storage/sql/ai_settings_test.go),
// against a live MongoDB.
func TestMongoAISettings(t *testing.T) {
	s, _ := newTraceMongo(t)
	st, ok := s.(storage.AISettingsStore)
	if !ok {
		t.Fatal("the MongoDB store does not implement storage.AISettingsStore")
	}
	ctx := t.Context()
	if _, err := st.GetAISettings(ctx, "tenant-a"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("no settings yet: err = %v", err)
	}
	a := storage.AISettings{VHost: "tenant-a", UpdatedBy: "ada", Settings: connections.Settings{
		Residency:   connections.Policy{Restricted: true},
		Connections: []connections.Connection{{Name: "main", Provider: "ollama", Model: "m"}},
	}}
	if err := st.PutAISettings(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := st.PutAISettings(ctx, a); !errors.Is(err, storage.ErrAISettingsConflict) {
		t.Fatalf("a second first save: err = %v, want a conflict", err)
	}
	got, err := st.GetAISettings(ctx, "tenant-a")
	if err != nil || got.Revision != 1 || len(got.Connections) != 1 || !got.Residency.Restricted || got.UpdatedBy != "ada" {
		t.Fatalf("round trip = %+v, %v", got, err)
	}
	if err := st.PutAISettings(ctx, got); err != nil {
		t.Fatal(err)
	}
	if err := st.PutAISettings(ctx, got); !errors.Is(err, storage.ErrAISettingsConflict) {
		t.Fatalf("a stale save: err = %v, want a conflict", err)
	}
	if err := st.DeleteAISettings(ctx, "tenant-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetAISettings(ctx, "tenant-a"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("after deleting: err = %v", err)
	}
}
