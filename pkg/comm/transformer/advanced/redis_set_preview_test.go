// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package advanced

import (
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// TestRedisSetWritesNothingInAPreview. A simulation ran the step for real, so
// pressing Test put the sample record's key into the Redis that live workflows
// and their readers use. A preview passes the record on and writes nothing.
func TestRedisSetWritesNothingInAPreview(t *testing.T) {
	tr, mr := newRedisSetFixture(t)
	sb := sqlutil.NewSandbox(t.Context())
	t.Cleanup(func() { _ = sb.Rollback() })
	ctx := sqlutil.WithSandbox(t.Context(), sb)
	msg := message.AcquireMessage()
	t.Cleanup(msg.Release)
	message.PopulateFromMap(msg, map[string]any{"id": 7, "name": "Ada"})

	out, err := tr.Transform(ctx, msg, map[string]any{"addr": mr.Addr(), "key": "user:{{.id}}", "value": "{{.name}}"})

	if err != nil {
		t.Fatalf("Transform: %v", err)
	}
	if mr.Exists("user:7") {
		t.Error("a preview wrote user:7 to the live Redis")
	}
	if out == nil || out.Data()["name"] != "Ada" {
		t.Errorf("record = %v, want it passed on unchanged", out)
	}
}

// TestRedisSetStillRefusesAMisconfigurationInAPreview: skipping the write must
// not hide a node that could never work.
func TestRedisSetStillRefusesAMisconfigurationInAPreview(t *testing.T) {
	tr, mr := newRedisSetFixture(t)
	sb := sqlutil.NewSandbox(t.Context())
	t.Cleanup(func() { _ = sb.Rollback() })
	ctx := sqlutil.WithSandbox(t.Context(), sb)
	msg := message.AcquireMessage()
	t.Cleanup(msg.Release)
	message.PopulateFromMap(msg, map[string]any{"id": 7})

	if _, err := tr.Transform(ctx, msg, map[string]any{"addr": mr.Addr(), "key": "k", "timeout": "soon"}); err == nil {
		t.Error("a preview accepted a timeout that is not a duration")
	}
}
