// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package cdp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// dial connects to a browser that answers each message with what answer
// returns; an empty answer is none.
func dial(t *testing.T, handler Handler, answer func(msg map[string]any) string) *Conn {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{}
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		for {
			var msg map[string]any
			if ws.ReadJSON(&msg) != nil {
				return
			}
			for line := range strings.Lines(answer(msg)) {
				if line = strings.TrimSpace(line); line == "hang up" {
					return
				}
				if ws.WriteMessage(websocket.TextMessage, []byte(line)) != nil {
					return
				}
			}
		}
	}))
	t.Cleanup(srv.Close)
	c, err := Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http"), "", handler)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestCallGetsItsOwnAnswer(t *testing.T) {
	t.Parallel()
	var held string
	// The first answer comes after the second: each must reach its own call.
	c := dial(t, nil, func(m map[string]any) string {
		id := map[string]string{"1": `{"id":1,"result":{"v":"one"}}`, "2": `{"id":2,"result":{"v":"two"}}`}
		if m["id"] == float64(1) {
			held = id["1"]
			return ""
		}
		return id["2"] + "\n" + held
	})
	got := make([]string, 2)
	var wg sync.WaitGroup
	call := func(i int) {
		var out struct{ V string }
		if err := c.Call(t.Context(), "", "X", nil, &out); err != nil {
			t.Error(err)
		}
		got[i] = out.V
	}
	wg.Go(func() { call(0) })
	for {
		c.mu.Lock()
		sent := c.nextID == 1
		c.mu.Unlock()
		if sent {
			break
		}
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	wg.Go(func() { call(1) })
	wg.Wait()
	if got[0] != "one" || got[1] != "two" {
		t.Errorf("answers = %v", got)
	}
}

func TestCallSaysWhatTheBrowserRefused(t *testing.T) {
	t.Parallel()
	c := dial(t, nil, func(map[string]any) string { return `{"id":1,"error":{"code":-32000,"message":"no such page"}}` })
	err := c.Call(t.Context(), "s", "Page.navigate", nil, nil)
	var refused *Error
	if !errors.As(err, &refused) || refused.Code != -32000 || !strings.Contains(err.Error(), "Page.navigate: no such page") {
		t.Errorf("err = %v", err)
	}
}

func TestEventsArriveWithTheirSession(t *testing.T) {
	t.Parallel()
	events := make(chan Event, 1)
	c := dial(t, func(_ *Conn, ev Event) { events <- ev }, func(map[string]any) string {
		return `{"method":"Page.loaded","sessionId":"s1","params":{"a":1}}`
	})
	if err := c.Send("s1", "Page.enable", nil); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-events:
		if ev.Session != "s1" || ev.Method != "Page.loaded" || string(ev.Params) != `{"a":1}` {
			t.Errorf("event = %+v", ev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
}

// A browser that crashed, or never answers, ends the call: a run waits for
// neither.
func TestCallEndsWithTheConnectionAndTheContext(t *testing.T) {
	t.Parallel()
	c := dial(t, nil, func(map[string]any) string { return "hang up" })
	if err := c.Call(t.Context(), "", "X", nil, nil); !errors.Is(err, ErrClosed) {
		t.Errorf("after a crash: %v", err)
	}
	if err := c.Call(t.Context(), "", "X", nil, nil); !errors.Is(err, ErrClosed) {
		t.Errorf("on a closed connection: %v", err)
	}

	silent := dial(t, nil, func(map[string]any) string { return "" })
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := silent.Call(ctx, "", "X", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("without an answer: %v", err)
	}
	silent.mu.Lock()
	defer silent.mu.Unlock()
	if len(silent.pending) != 0 {
		t.Errorf("%d calls are still waited for", len(silent.pending))
	}
}
