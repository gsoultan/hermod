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
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/comm/transformer"
)

// loopForever is (module (func (export "transform") (loop (br 0)))).
var loopForever = []byte{
	0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,
	0x01, 0x04, 0x01, 0x60, 0x00, 0x00,
	0x03, 0x02, 0x01, 0x00,
	0x07, 0x0d, 0x01, 0x09, 't', 'r', 'a', 'n', 's', 'f', 'o', 'r', 'm', 0x00, 0x00,
	0x0a, 0x09, 0x01, 0x07, 0x00, 0x03, 0x40, 0x0c, 0x00, 0x0b, 0x0b,
}

// namedLoopForever is loopForever with a name section naming the module "m",
// as Rust and TinyGo builds carry.
var namedLoopForever = append(append([]byte{}, loopForever...),
	0x00, 0x09, 0x04, 'n', 'a', 'm', 'e', 0x00, 0x02, 0x01, 'm')

// returnsWithin runs f and fails the test if it has not returned by limit.
func returnsWithin(t *testing.T, limit time.Duration, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("still running after %s", limit)
	}
}

// A Lua script that never finished (a loop whose exit was never reached) held
// the workflow forever: the script ignored the context, so neither stopping
// the workflow nor any deadline ended it, and the stuck goroutine and its Lua
// state were never freed. Nothing failed, so nobody was told.
func TestLuaScriptThatNeverEndsIsStopped(t *testing.T) {
	tr, _ := transformer.Get("lua")
	config, err := tr.(transformer.PreparedTransformer).Prepare(map[string]any{"script": "while true do end"})
	if err != nil {
		t.Fatal(err)
	}
	t.Run("when the workflow stops", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		returnsWithin(t, 5*time.Second, func() {
			msg := message.AcquireMessage()
			if _, err := tr.Transform(ctx, msg, config); err == nil {
				t.Error("a script stopped mid-run reported no error")
			}
		})
	})
	t.Run("at the run limit", func(t *testing.T) {
		defer func(old time.Duration) { scriptRunLimit = old }(scriptRunLimit)
		scriptRunLimit = 200 * time.Millisecond
		returnsWithin(t, 5*time.Second, func() {
			msg := message.AcquireMessage()
			_, err := tr.Transform(t.Context(), msg, config)
			if err == nil || !strings.Contains(err.Error(), "did not finish") {
				t.Errorf("err = %v, want one saying the script did not finish", err)
			}
		})
	})
	t.Run("the pooled state still works", func(t *testing.T) {
		ok, _ := tr.(transformer.PreparedTransformer).Prepare(map[string]any{"script": "msg.done = true"})
		msg := message.AcquireMessage()
		if _, err := tr.Transform(t.Context(), msg, ok); err != nil {
			t.Fatalf("a script after a stopped one: %v", err)
		}
		if msg.Data()["done"] != true {
			t.Errorf("data = %v", msg.Data())
		}
	})
}

// The same for WASM: the runtime was made without closing modules when the
// context ends, so a module that looped held the workflow forever.
func TestWasmModuleThatNeverEndsIsStopped(t *testing.T) {
	defer func(old time.Duration) { scriptRunLimit = old }(scriptRunLimit)
	scriptRunLimit = 200 * time.Millisecond
	tr, _ := transformer.Get("wasm")
	returnsWithin(t, 10*time.Second, func() {
		msg := message.AcquireMessage()
		_, err := tr.Transform(t.Context(), msg, map[string]any{"_parsed_bin": loopForever})
		if err == nil || !strings.Contains(err.Error(), "did not finish") {
			t.Errorf("err = %v, want one saying the module did not finish", err)
		}
	})
}

// A module built with a name section (Rust and TinyGo builds have one) could
// run for only one record at a time: wazero refuses a second instance of a
// named module, so every other record, from this workflow or any other using
// the module, failed with "has already been instantiated".
func TestWasmNamedModuleRunsForTwoRecordsAtOnce(t *testing.T) {
	defer func(old time.Duration) { scriptRunLimit = old }(scriptRunLimit)
	scriptRunLimit = 300 * time.Millisecond
	tr, _ := transformer.Get("wasm")
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			msg := message.AcquireMessage()
			_, err := tr.Transform(t.Context(), msg, map[string]any{"_parsed_bin": namedLoopForever})
			if err != nil && strings.Contains(err.Error(), "instantiate") {
				t.Errorf("a second record could not run the module: %v", err)
			}
		})
	}
	wg.Wait()
}
