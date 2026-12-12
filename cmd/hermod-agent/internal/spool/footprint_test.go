// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package spool

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The agent runs on small machines with SD cards. These tests hold the spool
// to doing no more disk work, and making no more garbage, than its job needs.

// Stats used to read the oldest waiting record back from disk by scanning its
// segment from the start, on every call. The uplink calls it before each batch
// it sends, so with a backlog of 16k records each call cost 1.3 ms and 40k
// allocations: draining a backlog was quadratic in its size.
func TestStatsDoesNotRescanTheSpool(t *testing.T) {
	s := mustOpen(t, t.TempDir(), Options{})
	recs := benchRecordsT(256)
	for range 32 {
		if _, err := s.Append(recs); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Ack(4000); err != nil {
		t.Fatal(err)
	}
	_ = s.Stats()
	if n := testing.AllocsPerRun(100, func() { _ = s.Stats() }); n > 0 {
		t.Fatalf("Stats allocates %.0f times per call; it should only read counters", n)
	}
	if got, want := s.Stats().OldestUnixNano, recs[4000%256].ReceivedAt; got != want {
		t.Fatalf("oldest = %d, want %d", got, want)
	}
}

// The oldest waiting record's time follows acknowledgements forward.
func TestStatsOldestFollowsAcks(t *testing.T) {
	s := mustOpen(t, t.TempDir(), Options{SegmentBytes: 512})
	for i := range 40 {
		r := rec("a", "0123456789")
		r.ReceivedAt = int64(i + 1)
		if _, err := s.Append([]Record{r}); err != nil {
			t.Fatal(err)
		}
	}
	for _, acked := range []uint64{0, 1, 5, 17, 18, 30, 39} {
		if err := s.Ack(acked); err != nil {
			t.Fatal(err)
		}
		if got, want := s.Stats().OldestUnixNano, int64(acked+1); got != want {
			t.Fatalf("after ack %d: oldest = %d, want %d", acked, got, want)
		}
	}
	if err := s.Ack(40); err != nil {
		t.Fatal(err)
	}
	if got := s.Stats().OldestUnixNano; got != 0 {
		t.Fatalf("nothing waiting: oldest = %d, want 0", got)
	}
}

// An acknowledgement used to rewrite state.json with three syncs (file,
// rename, directory) every time, which on an SD card is both slow (0.3 ms
// here, far more on a Pi) and wear. The server already remembers what it
// acknowledged and says so in its welcome, so the spool may save it lazily;
// what must hold is that Close saves it and that nothing is lost.
func TestAckSavesStateAtMostOncePerInterval(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, Options{SyncEvery: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if _, err := s.Append([]Record{rec("a", "x")}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Ack(1); err != nil {
		t.Fatal(err)
	}
	first := readStateFile(t, dir)
	for i := uint64(2); i <= 9; i++ {
		if err := s.Ack(i); err != nil {
			t.Fatal(err)
		}
	}
	if got := readStateFile(t, dir); got != first {
		t.Fatalf("state.json rewritten within the interval: %q, was %q", got, first)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s2 := mustOpen(t, dir, Options{})
	if st := s2.Stats(); st.AckedSeq != 9 || st.Waiting != 1 {
		t.Fatalf("after reopen: acked %d waiting %d, want 9 and 1", st.AckedSeq, st.Waiting)
	}
}

// Flush saves a pending acknowledgement, for the heartbeat to call.
func TestFlushSavesAPendingAck(t *testing.T) {
	dir := t.TempDir()
	s := mustOpen(t, dir, Options{SyncEvery: time.Hour})
	for range 3 {
		_, _ = s.Append([]Record{rec("a", "x")})
	}
	_ = s.Ack(1)
	_ = s.Ack(2)
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	st, err := loadState(dir)
	if err != nil || st.Acked != 2 {
		t.Fatalf("saved acked = %d (%v), want 2", st.Acked, err)
	}
}

// A crash loses at most the acknowledgements since the last save; the
// records come back as waiting, never as gone, and sequence numbers still
// never repeat.
func TestALostAckResendsRatherThanLoses(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, Options{SyncEvery: time.Hour, SegmentBytes: 256})
	if err != nil {
		t.Fatal(err)
	}
	for range 30 {
		_, _ = s.Append([]Record{rec("a", "0123456789")})
	}
	_ = s.Ack(3)
	_ = s.Ack(25) // deletes segments, so it is saved at once
	_ = s.Ack(27)
	// No Close: a power cut.
	s.mu.Lock()
	_ = s.active.Close()
	s.closeReader()
	s.closed = true
	s.mu.Unlock()
	s2 := mustOpen(t, dir, Options{})
	st := s2.Stats()
	if st.AckedSeq < 25 || st.AckedSeq > 27 || st.LastSeq != 30 {
		t.Fatalf("after crash: acked %d last %d; want acked 25-27, last 30", st.AckedSeq, st.LastSeq)
	}
	next, _ := s2.Append([]Record{rec("a", "y")})
	if next[0].Seq != 31 {
		t.Fatalf("seq after crash = %d, want 31", next[0].Seq)
	}
}

func readStateFile(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, stateFile))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func benchRecordsT(n int) []Record {
	recs := make([]Record, n)
	for i := range recs {
		recs[i] = Record{DeviceID: "usb:0403:6001:A10K", Port: "/dev/ttyUSB0", ReceivedAt: 1700000000000000000 + int64(i), Raw: make([]byte, 64)}
	}
	return recs
}

// Appending a batch reuses the spool's own buffer: the only work per record
// is encoding it.
func TestAppendDoesNotAllocatePerRecord(t *testing.T) {
	s := mustOpen(t, t.TempDir(), Options{})
	recs := benchRecordsT(256)
	_, _ = s.Append(recs)
	if n := testing.AllocsPerRun(20, func() { _, _ = s.Append(recs) }); n > 2 {
		t.Fatalf("Append of 256 records allocates %.0f times; want at most 2", n)
	}
}

// Reading a batch back costs a few allocations per batch, not several per
// record: payloads share a slab, and device ids and ports are interned.
func TestReadFromAllocatesPerBatchNotPerRecord(t *testing.T) {
	s := mustOpen(t, t.TempDir(), Options{})
	recs := benchRecordsT(256)
	for range 4 {
		_, _ = s.Append(recs)
	}
	var after uint64
	n := testing.AllocsPerRun(20, func() {
		got, err := s.ReadFrom(after, 256)
		if err != nil || len(got) != 256 {
			t.Fatalf("ReadFrom: %d records, %v", len(got), err)
		}
		after = got[len(got)-1].Seq % 1024
	})
	if n > 4 {
		t.Fatalf("ReadFrom of 256 records allocates %.0f times; want at most 4", n)
	}
}

// Records read back keep their own bytes: a later read must not change an
// earlier one's payload, though they share a slab.
func TestReadFromRecordsDoNotAlias(t *testing.T) {
	s := mustOpen(t, t.TempDir(), Options{})
	for i := range 600 {
		_, _ = s.Append([]Record{rec("a", string(rune('a'+i%26)))})
	}
	first, _ := s.ReadFrom(0, 300)
	want := make([]string, len(first))
	for i, r := range first {
		want[i] = string(r.Raw)
	}
	_, _ = s.ReadFrom(300, 300)
	_, _ = s.ReadFrom(0, 600)
	for i, r := range first {
		if string(r.Raw) != want[i] || r.DeviceID != "a" {
			t.Fatalf("record %d changed: %q, want %q", i, r.Raw, want[i])
		}
	}
}

// ReadInto reuses the caller's slice and its own payload buffer, so a steady
// stream of batches allocates nothing at all.
func TestReadIntoAllocatesNothing(t *testing.T) {
	s := mustOpen(t, t.TempDir(), Options{})
	recs := benchRecordsT(256)
	for range 4 {
		_, _ = s.Append(recs)
	}
	var dst []Record
	var after uint64
	read := func() {
		var err error
		if dst, err = s.ReadInto(dst, after, 256); err != nil || len(dst) != 256 {
			t.Fatalf("ReadInto: %d records, %v", len(dst), err)
		}
		after = dst[len(dst)-1].Seq % 1024
	}
	read()
	if n := testing.AllocsPerRun(20, read); n > 0 {
		t.Fatalf("ReadInto allocates %.0f times per batch; want 0", n)
	}
}

// ReadInto's buffer is its own: records from ReadFrom keep their bytes.
func TestReadIntoLeavesReadFromRecordsAlone(t *testing.T) {
	s := mustOpen(t, t.TempDir(), Options{})
	for i := range 100 {
		_, _ = s.Append([]Record{rec("a", string(rune('a'+i%26)))})
	}
	kept, _ := s.ReadFrom(0, 100)
	var dst []Record
	for range 5 {
		dst, _ = s.ReadInto(dst, 50, 50)
	}
	for i, r := range kept {
		if string(r.Raw) != string(rune('a'+i%26)) {
			t.Fatalf("record %d = %q after ReadInto", i, r.Raw)
		}
	}
}
