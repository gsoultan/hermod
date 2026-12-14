// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package redis

import (
	"testing"

	"github.com/alicebob/miniredis/v2"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// A sink that continues after its write passes on the stream and the entry
// id Redis gave the record, or duplicate when the record's id was seen
// before and nothing was added.
func TestTheAnswerNamesTheStreamEntry(t *testing.T) {
	mr := miniredis.RunT(t)
	snk, err := NewRedisSink(mr.Addr(), "", "orders", nil)
	if err != nil {
		t.Fatalf("NewRedisSink: %v", err)
	}
	t.Cleanup(func() { _ = snk.Close() })

	write := func() map[string]any {
		msg := message.AcquireMessage()
		defer msg.Release()
		msg.SetID("o-1042")
		msg.SetPayload([]byte(`{}`))
		answer, err := hermod.WriteWithAnswer(t.Context(), snk, msg, true)
		if err != nil {
			t.Fatalf("write: %v", err)
		}
		return answer
	}

	first := write()
	if first["stream"] != "orders" || first["duplicate"] != false {
		t.Errorf("first answer = %v, want stream orders and duplicate false", first)
	}
	if id, _ := first["id"].(string); id == "" {
		t.Errorf("first answer has no entry id: %v", first)
	}
	if again := write(); again["duplicate"] != true {
		t.Errorf("repeat answer = %v, want duplicate true", again)
	}
	if got := hermod.AnswerFieldOf(snk); got != "published" {
		t.Errorf("AnswerField = %q, want published", got)
	}
}
