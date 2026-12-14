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

package nats

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/nats-io/nats.go"
)

// TestJetStreamWriteAnswerReportsTheSequence: the answer is the stream's
// acknowledgement; two writes get consecutive sequence numbers.
//
//	HERMOD_INTEGRATION=1 NATS_URL=nats://127.0.0.1:4222 \
//	go test -tags=integration ./pkg/comm/sink/nats/
func TestJetStreamWriteAnswerReportsTheSequence(t *testing.T) {
	url := os.Getenv("NATS_URL")
	if os.Getenv("HERMOD_INTEGRATION") != "1" || url == "" {
		t.Skip("integration: set HERMOD_INTEGRATION=1 and NATS_URL to run")
	}
	name := fmt.Sprintf("ANSWER_%d", time.Now().UnixNano())
	nc, err := nats.Connect(url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(nc.Close)
	js, err := nc.JetStream()
	if err != nil {
		t.Fatalf("jetstream: %v", err)
	}
	if _, err := js.AddStream(&nats.StreamConfig{Name: name, Subjects: []string{name + ".>"}}); err != nil {
		t.Fatalf("add stream: %v", err)
	}
	t.Cleanup(func() { _ = js.DeleteStream(name) })

	sink, err := NewNatsJetStreamSink(url, name+".orders", "", "", "", nil)
	if err != nil {
		t.Fatalf("new sink: %v", err)
	}
	t.Cleanup(func() { _ = sink.Close() })

	write := func() map[string]any {
		msg := message.AcquireMessage()
		t.Cleanup(func() { message.ReleaseMessage(msg) })
		msg.SetPayload([]byte(`{"n":1}`))
		got, err := sink.WriteAnswer(t.Context(), msg)
		if err != nil {
			t.Fatalf("write: %v", err)
		}
		return got
	}
	first, second := write(), write()
	if first["stream"] != name || first["sequence"] != uint64(1) || second["sequence"] != uint64(2) {
		t.Fatalf("answers %v then %v, want stream %s at sequences 1 and 2", first, second, name)
	}
}
