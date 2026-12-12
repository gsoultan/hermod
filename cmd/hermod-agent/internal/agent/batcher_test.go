// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package agent

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/gsoultan/hermod/cmd/hermod-agent/internal/spool"
)

func testBatcher(t *testing.T) (*batcher, *spool.Spool) {
	t.Helper()
	sp, err := spool.Open(t.TempDir(), spool.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sp.Close() })
	return newBatcher(sp, slog.New(slog.NewTextHandler(io.Discard, nil))), sp
}

// The batcher's flush timer used to run every 20 ms whether or not anything
// was waiting: 50 wake-ups a second, for ever, on a machine that may be
// reading one sensor a minute. It runs only while a record waits.
func TestBatcherSleepsWhenIdle(t *testing.T) {
	b, _ := testBatcher(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); b.run(ctx) }()
	time.Sleep(300 * time.Millisecond)
	cancel()
	<-done
	if n := b.wakes.Load(); n > 0 {
		t.Fatalf("idle batcher woke %d times in 300 ms; want 0", n)
	}
}

// A record still reaches the spool within the flush interval.
func TestBatcherFlushesARecordPromptly(t *testing.T) {
	b, sp := testBatcher(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); b.run(ctx) }()
	defer func() { cancel(); <-done }()
	time.Sleep(100 * time.Millisecond)
	b.add(ctx, spool.Record{DeviceID: "d", Raw: []byte("x")})
	deadline := time.Now().Add(2 * time.Second)
	for sp.Stats().LastSeq != 1 {
		if time.Now().After(deadline) {
			t.Fatal("record never reached the spool")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
