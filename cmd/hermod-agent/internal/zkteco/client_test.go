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
	"errors"
	"slices"
	"testing"
	"time"
)

func punchTable(n int) []byte {
	recs := make([][]byte, n)
	for i := range n {
		recs[i] = att40(uint16(i+1), "10"+string(rune('0'+i%10)), 1, punchAt.Add(time.Duration(i)*time.Minute), byte(i%2))
	}
	return withTotal(recs...)
}

// forbidden are commands a read-only client must never send: clear data,
// clear the log, clear admins, delete users or templates, disable the device,
// restart, power off, write users or templates, set the time.
var forbidden = []uint16{14, 15, 20, 18, 19, 1003, 1004, 1005, 8, 10, 202}

func assertReadOnly(t *testing.T, d *fakeDevice) {
	t.Helper()
	for _, c := range d.seen() {
		if slices.Contains(forbidden, c) {
			t.Errorf("the client sent command %d, which changes the device", c)
		}
	}
}

func TestClientReadsInfoAndPunchesOverTCP(t *testing.T) {
	d := newFakeDevice(t)
	d.punches, d.punchCount = punchTable(3), 3
	d.clock = encodeTime(punchAt)
	d.chunked = 40 // force PREPARE_DATA with several DATA packets
	c, err := Dial(t.Context(), d.serveTCP(), Options{Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	info, err := c.Info(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if info != (Info{SerialNumber: "CN8R2134500127", Model: "SpeedFace-V5L", Platform: "ZMM220_TFT", Firmware: "Ver 6.60 Apr 2023"}) {
		t.Fatalf("info = %+v", info)
	}
	sizes, err := c.Sizes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if sizes.Punches != 3 || sizes.PunchCapacity != 100000 || sizes.UserCapacity != 3000 {
		t.Fatalf("sizes = %+v", sizes)
	}
	clock, err := c.Clock(t.Context())
	if err != nil || !clock.Equal(punchAt) {
		t.Fatalf("clock = %v, %v", clock, err)
	}
	got, err := c.Punches(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[2].UID != 3 || !got[2].Time.Equal(punchAt.Add(2*time.Minute)) {
		t.Fatalf("punches = %+v", got)
	}
	assertReadOnly(t, d)
}

func TestClientReadsPunchesOverUDP(t *testing.T) {
	d := newFakeDevice(t)
	d.punches, d.punchCount = punchTable(30), 30 // 1204 bytes: two UDP data packets
	d.chunked = 1024
	c, err := Dial(t.Context(), d.serveUDP(), Options{Network: "udp", Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	got, err := c.Punches(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 30 {
		t.Fatalf("read %d punches, want 30", len(got))
	}
}

func TestClientTakesASmallTableSentAtOnce(t *testing.T) {
	d := newFakeDevice(t)
	d.punches, d.punchCount = punchTable(2), 2
	d.small = true
	c, err := Dial(t.Context(), d.serveTCP(), Options{Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	got, err := c.Punches(t.Context())
	if err != nil || len(got) != 2 {
		t.Fatalf("got %d punches, %v", len(got), err)
	}
}

func TestClientSkipsTheReadWhenTheLogIsEmpty(t *testing.T) {
	d := newFakeDevice(t)
	c, err := Dial(t.Context(), d.serveTCP(), Options{Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	got, err := c.Punches(t.Context())
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
	if slices.Contains(d.seen(), cmdPrepareBuffer) {
		t.Fatal("an empty log was read anyway")
	}
}

func TestClientAnswersTheCommKey(t *testing.T) {
	d := newFakeDevice(t)
	d.commKey = 123456
	c, err := Dial(t.Context(), d.serveTCP(), Options{CommKey: 123456, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Info(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestClientReportsAWrongCommKey(t *testing.T) {
	d := newFakeDevice(t)
	d.commKey = 123456
	_, err := Dial(t.Context(), d.serveTCP(), Options{CommKey: 1, Timeout: 2 * time.Second})
	if !errors.Is(err, ErrCommKey) {
		t.Fatalf("err = %v, want ErrCommKey", err)
	}
}

func TestClientReadsUsersWithoutPasswords(t *testing.T) {
	d := newFakeDevice(t)
	u := make([]byte, 72)
	u[0], u[2] = 7, 0
	copy(u[3:], "secret")
	copy(u[11:], "Siti Rahma")
	copy(u[48:], "1024")
	d.users, d.userCount = withTotal(u), 1
	c, err := Dial(t.Context(), d.serveTCP(), Options{Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	users, err := c.Users(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 1 || users[0].Name != "Siti Rahma" || users[0].UserID != "1024" {
		t.Fatalf("users = %+v", users)
	}
	assertReadOnly(t, d)
}

func TestClientReceivesLivePunches(t *testing.T) {
	d := newFakeDevice(t)
	c, err := Dial(t.Context(), d.serveTCP(), Options{Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Listen(t.Context()); err != nil {
		t.Fatal(err)
	}
	ev := append(append(fixed("1024", 24), 15, 0), 26, 12, 2, 8, 57, 13)
	d.events <- ev
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	got, err := c.Next(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Punch{UserID: "1024", Time: punchAt, Verify: 15}); len(got) != 1 || got[0] != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	// The event was acknowledged, as firmware expects before sending more.
	deadline := time.Now().Add(time.Second)
	for !slices.Contains(d.seen(), replyOK) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !slices.Contains(d.seen(), replyOK) {
		t.Fatal("the event was not acknowledged")
	}
}

func TestClientKeepsAnEventThatArrivesDuringARead(t *testing.T) {
	// A punch can arrive between a request and its reply. It must not be
	// taken for the reply, nor lost.
	d := newFakeDevice(t)
	d.punches, d.punchCount = punchTable(1), 1
	c, err := Dial(t.Context(), d.serveTCP(), Options{Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Listen(t.Context()); err != nil {
		t.Fatal(err)
	}
	d.events <- append(append(fixed("2048", 24), 1, 1), 26, 12, 2, 9, 0, 0)
	time.Sleep(50 * time.Millisecond) // let the event reach the socket first
	got, err := c.Punches(t.Context())
	if err != nil || len(got) != 1 {
		t.Fatalf("punches %v, %v", got, err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	ev, err := c.Next(ctx)
	if err != nil || len(ev) != 1 || ev[0].UserID != "2048" {
		t.Fatalf("event %v, %v", ev, err)
	}
}

func TestClientNextEndsWithItsContext(t *testing.T) {
	d := newFakeDevice(t)
	c, err := Dial(t.Context(), d.serveTCP(), Options{Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.Next(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the context's", err)
	}
}

func TestClientCloseIsIdempotent(t *testing.T) {
	d := newFakeDevice(t)
	c, err := Dial(t.Context(), d.serveTCP(), Options{Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if _, err := c.Info(t.Context()); err == nil {
		t.Fatal("a closed client still answered")
	}
}
