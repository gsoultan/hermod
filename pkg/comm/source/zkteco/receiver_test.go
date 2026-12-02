// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package zkteco

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
)

type clockClient struct {
	t    *testing.T
	recv *Receiver
	addr string
}

func (c clockClient) do(method, target, body string) (int, string) {
	c.t.Helper()
	req := httptest.NewRequestWithContext(c.t.Context(), method, target, strings.NewReader(body))
	if c.addr != "" {
		req.RemoteAddr = c.addr
	}
	w := httptest.NewRecorder()
	c.recv.ServeHTTP(w, req)
	b, _ := io.ReadAll(w.Result().Body)
	return w.Code, string(b)
}

func newSource(t *testing.T, r *Receiver, cfg SourceConfig) *Source {
	t.Helper()
	s, err := NewSource(r, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func read(t *testing.T, s *Source) hermod.Message {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	msg, err := s.Read(ctx)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	return msg
}

func payload(t *testing.T, msg hermod.Message) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(msg.Payload(), &out); err != nil {
		t.Fatalf("payload %s: %v", msg.Payload(), err)
	}
	return out
}

func TestNewSourceRefusesWhatItCannotServe(t *testing.T) {
	r := NewReceiver(10)
	for name, cfg := range map[string]SourceConfig{
		"no serial":   {},
		"bad serial":  {Serials: []string{"SN 1"}},
		"bad zone":    {Serials: []string{"SN1"}, TimeZone: "Mars/Olympus"},
		"bad network": {Serials: []string{"SN1"}, AllowFrom: []string{"10.0.0.0/99"}},
	} {
		if s, err := NewSource(r, cfg); err == nil {
			_ = s.Close()
			t.Errorf("%s: built", name)
		}
	}
}

// A clock no workflow reads is refused, so it keeps its punches and sends
// them again later, instead of Hermod answering OK for data nobody took.
func TestAClockNoSourceReadsIsRefused(t *testing.T) {
	c := clockClient{t: t, recv: NewReceiver(10)}
	if code, body := c.do("POST", "/iclock/cdata?SN=SN9&table=ATTLOG&Stamp=1", "1\t2026-12-02 08:00:00\t0\t1\n"); code != http.StatusNotFound || strings.HasPrefix(body, "OK") {
		t.Fatalf("unknown clock: %d %q", code, body)
	}
	if code, _ := c.do("GET", "/iclock/cdata?SN=SN9&options=all", ""); code != http.StatusNotFound {
		t.Fatalf("options for an unknown clock: %d", code)
	}
	if code, _ := c.do("GET", "/iclock/cdata", ""); code != http.StatusBadRequest {
		t.Fatalf("no serial number: %d", code)
	}
}

func TestPunchesReachTheSourceAsNamedJSON(t *testing.T) {
	r := NewReceiver(10)
	s := newSource(t, r, SourceConfig{Serials: []string{"SN1"}, TimeZone: "Asia/Jakarta", Names: true})
	c := clockClient{t: t, recv: r}
	if code, body := c.do("POST", "/iclock/cdata?SN=SN1&table=OPERLOG&Stamp=1",
		"USER PIN=1024\tName=Siti Rahma\tPasswd=1\nFP PIN=1024\tFID=1\tTMP=xyz\n"); code != 200 || body != "OK: 2" {
		t.Fatalf("OPERLOG: %d %q", code, body)
	}
	code, body := c.do("POST", "/iclock/cdata?SN=SN1&table=ATTLOG&Stamp=2",
		"1024\t2026-12-02 08:57:13\t0\t15\t0\n7\t2026-12-02 08:58:00\t1\t1\t0\n")
	if code != 200 || body != "OK: 2" {
		t.Fatalf("ATTLOG: %d %q", code, body)
	}
	m := read(t, s)
	p := payload(t, m)
	for k, v := range map[string]any{"type": "attendance", "device_sn": "SN1", "user_id": "1024", "name": "Siti Rahma",
		"time": "2026-12-02T08:57:13+07:00", "state": "check_in", "verify": "face"} {
		if p[k] != v {
			t.Errorf("%s = %v, want %v (%s)", k, p[k], v, m.Payload())
		}
	}
	if m.ID() != "SN1:1024:2026-12-02T08:57:13" || m.Operation() != hermod.OpCreate || m.Table() != "SN1" {
		t.Errorf("id %q op %q table %q", m.ID(), m.Operation(), m.Table())
	}
	if p := payload(t, read(t, s)); p["user_id"] != "7" || p["state"] != "check_out" || p["name"] != nil {
		t.Errorf("second punch = %v", p)
	}
}

func TestNamesAreLeftOffUnlessAsked(t *testing.T) {
	r := NewReceiver(10)
	s := newSource(t, r, SourceConfig{Serials: []string{"SN1"}})
	c := clockClient{t: t, recv: r}
	c.do("POST", "/iclock/cdata?SN=SN1&table=OPERLOG", "USER PIN=1\tName=Ada\n")
	c.do("POST", "/iclock/cdata?SN=SN1&table=ATTLOG", "1\t2026-12-02 08:57:13\t0\t1\n")
	if p := payload(t, read(t, s)); p["name"] != nil || p["time"] != "2026-12-02T08:57:13Z" {
		t.Fatalf("payload = %v", p)
	}
}

// The handshake asks for attendance and user changes only: the transfer flags
// never ask for fingerprint, face or photo uploads, and nothing in it sets
// the clock.
func TestOptionsAskForAttendanceNotTemplates(t *testing.T) {
	r := NewReceiver(10)
	newSource(t, r, SourceConfig{Serials: []string{"SN1"}})
	code, body := clockClient{t: t, recv: r}.do("GET", "/iclock/cdata?SN=SN1&options=all&pushver=2.4.1", "")
	if code != 200 || !strings.HasPrefix(body, "GET OPTION FROM: SN1\n") || !strings.Contains(body, "AttLog") {
		t.Fatalf("options: %d %q", code, body)
	}
	for _, never := range []string{"FP", "FACE", "Face", "Photo", "Pic", "TimeZone", "Bio"} {
		if strings.Contains(body, never) {
			t.Errorf("options mention %q: %q", never, body)
		}
	}
	if code, body := (clockClient{t: t, recv: r}).do("GET", "/iclock/getrequest?SN=SN1", ""); code != 200 || body != "OK" {
		t.Fatalf("getrequest: %d %q", code, body)
	}
	if code, body := (clockClient{t: t, recv: r}).do("POST", "/iclock/devicecmd?SN=SN1", "ID=1&Return=0"); code != 200 || body != "OK" {
		t.Fatalf("devicecmd: %d %q", code, body)
	}
}

// Other tables (photos, templates) are answered so the clock moves on, and
// their contents are thrown away.
func TestOtherUploadsAreDropped(t *testing.T) {
	r := NewReceiver(10)
	s := newSource(t, r, SourceConfig{Serials: []string{"SN1"}})
	if code, body := (clockClient{t: t, recv: r}).do("POST", "/iclock/cdata?SN=SN1&table=ATTPHOTO", "PIN=1\nCMD=uploadphoto\n...."); code != 200 || body != "OK" {
		t.Fatalf("ATTPHOTO: %d %q", code, body)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if m, err := s.Read(ctx); err == nil {
		t.Fatalf("a photo upload became a message: %s", m.Payload())
	}
}

func TestAllowFromRefusesOtherAddresses(t *testing.T) {
	r := NewReceiver(10)
	newSource(t, r, SourceConfig{Serials: []string{"SN1"}, AllowFrom: []string{"10.0.0.0/8"}})
	line := "1\t2026-12-02 08:57:13\t0\t1\n"
	if code, _ := (clockClient{t: t, recv: r, addr: "192.168.1.5:4000"}).do("POST", "/iclock/cdata?SN=SN1&table=ATTLOG", line); code != http.StatusForbidden {
		t.Fatalf("from outside: %d", code)
	}
	if code, body := (clockClient{t: t, recv: r, addr: "10.1.2.3:4000"}).do("POST", "/iclock/cdata?SN=SN1&table=ATTLOG", line); code != 200 || body != "OK: 1" {
		t.Fatalf("from inside: %d %q", code, body)
	}
}

// When the workflow is behind, the clock is told to try again rather than OK.
func TestAFullBufferIsRefused(t *testing.T) {
	r := NewReceiver(1)
	newSource(t, r, SourceConfig{Serials: []string{"SN1"}})
	code, _ := (clockClient{t: t, recv: r}).do("POST", "/iclock/cdata?SN=SN1&table=ATTLOG",
		"1\t2026-12-02 08:57:13\t0\t1\n2\t2026-12-02 08:57:14\t0\t1\n")
	if code != http.StatusServiceUnavailable {
		t.Fatalf("full buffer: %d", code)
	}
}

func TestATooLargeUploadIsRefused(t *testing.T) {
	r := NewReceiver(10)
	r.MaxBodyBytes = 64
	newSource(t, r, SourceConfig{Serials: []string{"SN1"}})
	code, _ := (clockClient{t: t, recv: r}).do("POST", "/iclock/cdata?SN=SN1&table=ATTLOG", strings.Repeat("1\t2026-12-02 08:57:13\t0\t1\n", 10))
	if code != http.StatusRequestEntityTooLarge {
		t.Fatalf("large upload: %d", code)
	}
}

// Testing a connection builds a source and closes it. That must not take the
// clock from the workflow reading it.
func TestAProbeDoesNotTakeTheClock(t *testing.T) {
	r := NewReceiver(10)
	running := newSource(t, r, SourceConfig{Serials: []string{"SN1"}})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	_, _ = running.Read(ctx) // reading: holds the clock
	cancel()
	probe, err := NewSource(r, SourceConfig{Serials: []string{"SN1"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := probe.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	_ = probe.Close()
	if code, _ := (clockClient{t: t, recv: r}).do("POST", "/iclock/cdata?SN=SN1&table=ATTLOG", "1\t2026-12-02 08:57:13\t0\t1\n"); code != 200 {
		t.Fatalf("after a probe closed: %d", code)
	}
	if p := payload(t, read(t, running)); p["user_id"] != "1" {
		t.Fatalf("payload %v", p)
	}
}
