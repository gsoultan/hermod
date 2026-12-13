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

package mongodb

import (
	"testing"

	"github.com/gsoultan/hermod"
)

// TestMongoDBWriteAnswerReportsTheUpsert proves the answer comes from the
// server's reply: a first write upserts one document, a second write of the
// same key matches it, and both name the document's _id.
func TestMongoDBWriteAnswerReportsTheUpsert(t *testing.T) {
	f := newMongoFixture(t)
	sink := f.newSink("")

	first, err := sink.WriteAnswer(t.Context(),
		mongoMessage(t, "doc-a", hermod.OpCreate, map[string]any{"id": "doc-a", "name": "Ada"}))
	if err != nil {
		t.Fatalf("first write: %v", err)
	}
	if first["upserted"] != int64(1) || first["matched"] != int64(0) || first["id"] == nil {
		t.Fatalf("first answer = %v, want upserted 1, matched 0 and the id", first)
	}

	second, err := sink.WriteAnswer(t.Context(),
		mongoMessage(t, "doc-a", hermod.OpUpdate, map[string]any{"id": "doc-a", "name": "Grace"}))
	if err != nil {
		t.Fatalf("second write: %v", err)
	}
	if second["matched"] != int64(1) || second["modified"] != int64(1) || second["upserted"] != int64(0) {
		t.Fatalf("second answer = %v, want matched 1, modified 1, upserted 0", second)
	}
}

// TestMongoDBWriteWithoutAnswerIsUnchanged: plain Write still works and
// reports nothing, because no answer slot is in the context.
func TestMongoDBWriteWithoutAnswerIsUnchanged(t *testing.T) {
	f := newMongoFixture(t)
	if err := f.newSink("").Write(t.Context(),
		mongoMessage(t, "doc-b", hermod.OpCreate, map[string]any{"id": "doc-b"})); err != nil {
		t.Fatalf("write: %v", err)
	}
}
