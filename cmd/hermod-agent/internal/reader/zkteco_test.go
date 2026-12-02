// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package reader

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/gsoultan/hermod/cmd/hermod-agent/internal/zkteco"
	pb "github.com/gsoultan/hermod/pkg/agent/proto"
)

var zkAt = time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)

// fakeClock is a ZKTeco clock behind the ZKTecoClient interface.
type fakeClock struct {
	mu      sync.Mutex
	punches []zkteco.Punch
	users   []zkteco.User
	events  chan []zkteco.Punch
	listens int
	dials   int
	dialErr error
}

func newFakeClock(punches ...zkteco.Punch) *fakeClock {
	return &fakeClock{punches: punches, events: make(chan []zkteco.Punch, 4)}
}

func (f *fakeClock) add(p ...zkteco.Punch) {
	f.mu.Lock()
	f.punches = append(f.punches, p...)
	f.mu.Unlock()
}

func (f *fakeClock) dial(context.Context, string, zkteco.Options) (ZKTecoClient, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dials++
	if f.dialErr != nil {
		return nil, f.dialErr
	}
	return f, nil
}

func (f *fakeClock) Info(context.Context) (zkteco.Info, error) {
	return zkteco.Info{SerialNumber: "SN1", Model: "K40", Firmware: "Ver 6.60"}, nil
}

func (f *fakeClock) Sizes(context.Context) (zkteco.Sizes, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return zkteco.Sizes{Punches: len(f.punches), PunchCapacity: 100000, Users: len(f.users)}, nil
}

func (f *fakeClock) Clock(context.Context) (time.Time, error) { return zkAt, nil }

func (f *fakeClock) Punches(context.Context) ([]zkteco.Punch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.punches), nil
}

func (f *fakeClock) Users(context.Context) ([]zkteco.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.users), nil
}

func (f *fakeClock) Listen(context.Context) error {
	f.mu.Lock()
	f.listens++
	f.mu.Unlock()
	return nil
}

func (f *fakeClock) Next(ctx context.Context) ([]zkteco.Punch, error) {
	select {
	case p := <-f.events:
		f.add(p...) // a live punch is also in the log
		return p, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (f *fakeClock) Close() error { return nil }

func punchOf(user string, minutes int, state int) zkteco.Punch {
	return zkteco.Punch{UserID: user, Time: zkAt.Add(time.Duration(minutes) * time.Minute), Verify: 1, State: state}
}

// zkHarness runs the reader against a fake clock and collects what it wrote.
type zkHarness struct {
	mu      sync.Mutex
	written []map[string]any
	cursor  *ZKTecoCursor
	failing bool
	status  []*pb.ZktecoStatus
}

func (h *zkHarness) config(f *fakeClock, s *pb.ZktecoSettings) ZKTecoConfig {
	return ZKTecoConfig{
		Settings:   s,
		Dial:       f.dial,
		CheckEvery: 20 * time.Millisecond,
		MinBackoff: 5 * time.Millisecond,
		Write: func(recs [][]byte) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.failing {
				return errors.New("disk full")
			}
			for _, r := range recs {
				var m map[string]any
				if err := json.Unmarshal(r, &m); err != nil {
					return err
				}
				h.written = append(h.written, m)
			}
			return nil
		},
		LoadCursor: func() (ZKTecoCursor, bool) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.cursor == nil {
				return ZKTecoCursor{}, false
			}
			return *h.cursor, true
		},
		SaveCursor: func(c ZKTecoCursor) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.cursor = &c
			return nil
		},
		OnDevice: func(st *pb.ZktecoStatus) {
			h.mu.Lock()
			h.status = append(h.status, st)
			h.mu.Unlock()
		},
	}
}

func (h *zkHarness) hasCursor() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cursor != nil
}

func (h *zkHarness) users() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, m := range h.written {
		out = append(out, m["user_id"].(string))
	}
	return out
}

// waitFor runs the reader until cond holds or a second passes.
func runUntil(t *testing.T, cfg ZKTecoConfig, cond func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); RunZKTeco(ctx, cfg) }()
	deadline := time.Now().Add(time.Second)
	for !cond() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	if !cond() {
		t.Fatal("condition not reached within a second")
	}
}

func TestZKTecoStartsAfterThePunchesAlreadyThere(t *testing.T) {
	f := newFakeClock(punchOf("1", 0, 0), punchOf("2", 1, 0))
	h := &zkHarness{}
	cfg := h.config(f, &pb.ZktecoSettings{Address: "x:4370"})
	runUntil(t, cfg, h.hasCursor)
	f.add(punchOf("3", 2, 1))
	runUntil(t, cfg, func() bool { return len(h.users()) == 1 })
	if got := h.users(); !slices.Equal(got, []string{"3"}) {
		t.Fatalf("wrote %v, want only the new punch", got)
	}
}

func TestZKTecoFromStartSendsTheWholeLogOnce(t *testing.T) {
	f := newFakeClock(punchOf("1", 0, 0), punchOf("2", 1, 0))
	h := &zkHarness{}
	cfg := h.config(f, &pb.ZktecoSettings{Address: "x:4370", FromStart: true})
	runUntil(t, cfg, func() bool { return len(h.users()) == 2 })
	// A restart with the saved cursor sends nothing again.
	time.Sleep(30 * time.Millisecond)
	runUntil(t, cfg, func() bool { return true })
	time.Sleep(60 * time.Millisecond)
	if got := h.users(); !slices.Equal(got, []string{"1", "2"}) {
		t.Fatalf("wrote %v", got)
	}
}

func TestZKTecoRecordIsTheDevicesRawValues(t *testing.T) {
	f := newFakeClock(zkteco.Punch{UID: 7, UserID: "1024", Time: zkAt, Verify: 15, State: 1, WorkCode: 3})
	h := &zkHarness{}
	runUntil(t, h.config(f, &pb.ZktecoSettings{Address: "x:4370", FromStart: true}), func() bool { return len(h.users()) == 1 })
	got := h.written[0]
	want := map[string]any{"type": "attendance", "device_sn": "SN1", "uid": 7.0, "user_id": "1024",
		"time": "2026-12-02T08:00:00", "verify_code": 15.0, "state_code": 1.0, "work_code": 3.0}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
	if _, ok := got["name"]; ok {
		t.Error("a name was set though users were not read")
	}
}

func TestZKTecoSamePunchTimeIsNotLost(t *testing.T) {
	// Two people punching in the same second: the cursor keeps both keys at
	// its time, so the second one read later is still new.
	f := newFakeClock(punchOf("1", 5, 0))
	h := &zkHarness{}
	cfg := h.config(f, &pb.ZktecoSettings{Address: "x:4370", FromStart: true})
	runUntil(t, cfg, func() bool { return len(h.users()) == 1 })
	f.add(punchOf("2", 5, 0))
	runUntil(t, cfg, func() bool { return len(h.users()) == 2 })
	time.Sleep(60 * time.Millisecond)
	if got := h.users(); !slices.Equal(got, []string{"1", "2"}) {
		t.Fatalf("wrote %v", got)
	}
}

func TestZKTecoLivePunchIsNotSentAgainByTheLogCheck(t *testing.T) {
	f := newFakeClock()
	h := &zkHarness{}
	cfg := h.config(f, &pb.ZktecoSettings{Address: "x:4370", Live: true})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); RunZKTeco(ctx, cfg) }()
	for f.listenCount() == 0 {
		time.Sleep(2 * time.Millisecond)
	}
	f.events <- []zkteco.Punch{punchOf("9", 10, 0)}
	time.Sleep(100 * time.Millisecond) // several log checks
	cancel()
	<-done
	if got := h.users(); !slices.Equal(got, []string{"9"}) {
		t.Fatalf("wrote %v, want the live punch once", got)
	}
}

func (f *fakeClock) listenCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.listens
}

func TestZKTecoClearedLogStartsOver(t *testing.T) {
	f := newFakeClock(punchOf("1", 0, 0), punchOf("2", 1, 0))
	h := &zkHarness{}
	cfg := h.config(f, &pb.ZktecoSettings{Address: "x:4370"})
	runUntil(t, cfg, h.hasCursor)
	// An administrator cleared the log; one punch since, earlier than the
	// cursor because the clock was also set back.
	f.mu.Lock()
	f.punches = []zkteco.Punch{punchOf("3", -60, 0)}
	f.mu.Unlock()
	runUntil(t, cfg, func() bool { return len(h.users()) == 1 })
	if got := h.users(); !slices.Equal(got, []string{"3"}) {
		t.Fatalf("wrote %v", got)
	}
}

func TestZKTecoUsersPutNamesOnPunches(t *testing.T) {
	f := newFakeClock(zkteco.Punch{UID: 12, Time: zkAt, Verify: 1}) // old firmware: uid only
	f.users = []zkteco.User{{UID: 12, UserID: "0311", Name: "Budi Santoso"}}
	h := &zkHarness{}
	runUntil(t, h.config(f, &pb.ZktecoSettings{Address: "x:4370", FromStart: true, ReadUsers: true}),
		func() bool { return len(h.users()) == 1 })
	if got := h.written[0]; got["user_id"] != "0311" || got["name"] != "Budi Santoso" {
		t.Fatalf("record = %v", got)
	}
}

func TestZKTecoUIDWithoutUsersBecomesTheUserID(t *testing.T) {
	f := newFakeClock(zkteco.Punch{UID: 12, Time: zkAt})
	h := &zkHarness{}
	runUntil(t, h.config(f, &pb.ZktecoSettings{Address: "x:4370", FromStart: true}),
		func() bool { return len(h.users()) == 1 })
	if got := h.written[0]["user_id"]; got != "12" {
		t.Fatalf("user_id = %v", got)
	}
}

func TestZKTecoFailedWriteKeepsTheCursor(t *testing.T) {
	f := newFakeClock(punchOf("1", 0, 0))
	h := &zkHarness{failing: true}
	cfg := h.config(f, &pb.ZktecoSettings{Address: "x:4370", FromStart: true})
	runUntil(t, cfg, func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.dials >= 2 })
	if h.hasCursor() {
		t.Fatalf("cursor advanced past an unwritten punch: %+v", h.cursor)
	}
	h.mu.Lock()
	h.failing = false
	h.mu.Unlock()
	runUntil(t, cfg, func() bool { return len(h.users()) == 1 })
}

func TestZKTecoReportsTheDeviceAndItsErrors(t *testing.T) {
	f := newFakeClock(punchOf("1", 0, 0))
	h := &zkHarness{}
	runUntil(t, h.config(f, &pb.ZktecoSettings{Address: "x:4370"}), func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return len(h.status) > 0 && h.status[len(h.status)-1].GetPunches() == 1
	})
	st := h.status[len(h.status)-1]
	if st.GetSerialNumber() != "SN1" || st.GetModel() != "K40" || st.GetClock() != "2026-12-02T08:00:00" || st.GetLastPunch() != "2026-12-02T08:00:00" {
		t.Fatalf("status = %v", st)
	}

	f2 := newFakeClock()
	f2.dialErr = zkteco.ErrCommKey
	h2 := &zkHarness{}
	var gotErr error
	cfg := h2.config(f2, &pb.ZktecoSettings{Address: "x:4370"})
	cfg.OnStatus = func(_ Status, err error) {
		if err != nil {
			h2.mu.Lock()
			gotErr = err
			h2.mu.Unlock()
		}
	}
	runUntil(t, cfg, func() bool { h2.mu.Lock(); defer h2.mu.Unlock(); return len(h2.status) > 0 && gotErr != nil })
	if !errors.Is(gotErr, zkteco.ErrCommKey) || h2.status[0].GetError() == "" {
		t.Fatalf("err %v, status %v", gotErr, h2.status)
	}
}
