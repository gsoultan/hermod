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
	"sort"
	"testing"
)

// A bit flipped on the card in the middle of a segment used to wedge the
// agent: every ReadFrom stopped at the bad frame with an error, the uplink
// dropped the stream and reconnected, read the same frame again, and nothing
// after it was ever sent while the spool filled. The records the bad frame
// hides are lost either way; what must not be lost is everything after them.

// corrupt flips a byte in the payload of the nth frame (from 0) of seg, whose
// frames all have the same size.
func corrupt(t *testing.T, seg string, frameSize, nth int) {
	t.Helper()
	b, err := os.ReadFile(seg)
	if err != nil {
		t.Fatal(err)
	}
	b[nth*frameSize+frameHeader+3] ^= 0xff
	if err := os.WriteFile(seg, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func segFiles(t *testing.T, dir string) []string {
	t.Helper()
	segs, _ := filepath.Glob(filepath.Join(dir, "*.seg"))
	sort.Strings(segs)
	return segs
}

func frameSizeOf(r Record) int {
	b, _ := appendFrame(nil, &r)
	return len(b)
}

func TestACorruptFrameInAnOldSegmentIsSkippedNotRetriedForever(t *testing.T) {
	dir := t.TempDir()
	r := rec("a", "0123456789")
	fs := frameSizeOf(r)
	s := mustOpen(t, dir, Options{SegmentBytes: int64(fs * 10)})
	for range 30 {
		if _, err := s.Append([]Record{r}); err != nil {
			t.Fatal(err)
		}
	}
	segs := segFiles(t, dir)
	if len(segs) != 3 {
		t.Fatalf("segments = %d, want 3", len(segs))
	}
	corrupt(t, segs[0], fs, 4) // seq 5

	var got []uint64
	var after uint64
	for range 10 {
		recs, err := s.ReadFrom(after, 7)
		if err != nil {
			t.Fatalf("ReadFrom(%d): %v", after, err)
		}
		if len(recs) == 0 {
			break
		}
		for _, r := range recs {
			got = append(got, r.Seq)
		}
		after = recs[len(recs)-1].Seq
	}
	if len(got) != 24 || got[3] != 4 || got[4] != 11 || got[len(got)-1] != 30 {
		t.Fatalf("read %v; want 1-4 then 11-30", got)
	}
	if st := s.Stats(); st.Dropped != 6 {
		t.Fatalf("dropped = %d, want the 6 records the bad frame hid", st.Dropped)
	}
	// The server acknowledges past the hole, and the segment goes.
	if err := s.Ack(30); err != nil {
		t.Fatal(err)
	}
}

func TestACorruptFrameInTheActiveSegmentStartsANewOne(t *testing.T) {
	dir := t.TempDir()
	r := rec("a", "0123456789")
	fs := frameSizeOf(r)
	s := mustOpen(t, dir, Options{})
	for range 10 {
		_, _ = s.Append([]Record{r})
	}
	corrupt(t, segFiles(t, dir)[0], fs, 6) // seq 7
	recs, err := s.ReadFrom(0, 100)
	if err != nil || len(recs) != 6 {
		t.Fatalf("ReadFrom: %d records, %v; want 6", len(recs), err)
	}
	if recs, err := s.ReadFrom(6, 100); err != nil || len(recs) != 0 {
		t.Fatalf("ReadFrom past the bad frame: %d, %v; want none and no error", len(recs), err)
	}
	next, err := s.Append([]Record{r})
	if err != nil || next[0].Seq != 11 {
		t.Fatalf("append after: %v %v", next, err)
	}
	recs, err = s.ReadFrom(6, 100)
	if err != nil || len(recs) != 1 || recs[0].Seq != 11 {
		t.Fatalf("ReadFrom after the new segment: %+v, %v; want seq 11", recs, err)
	}
	if st := s.Stats(); st.Dropped != 4 || st.OldestUnixNano == 0 {
		t.Fatalf("dropped = %d, oldest %d; want 4 and a time", st.Dropped, st.OldestUnixNano)
	}
}

// At Open a bad frame in a segment that is not the last one cuts the segment
// short, as a torn tail does, but those records were written and synced: they
// are counted as dropped, never lost silently.
func TestOpenCountsRecordsLostToACorruptSegment(t *testing.T) {
	dir := t.TempDir()
	r := rec("a", "0123456789")
	fs := frameSizeOf(r)
	s, _ := Open(dir, Options{SegmentBytes: int64(fs * 10)})
	for range 30 {
		_, _ = s.Append([]Record{r})
	}
	_ = s.Close()
	corrupt(t, segFiles(t, dir)[1], fs, 2) // seq 13

	s = mustOpen(t, dir, Options{SegmentBytes: int64(fs * 10)})
	st := s.Stats()
	if st.Dropped != 8 || st.LastSeq != 30 {
		t.Fatalf("dropped %d last %d; want 8 (seq 13-20) and 30", st.Dropped, st.LastSeq)
	}
	recs, err := s.ReadFrom(0, 100)
	if err != nil || len(recs) != 22 {
		t.Fatalf("read %d records, %v; want 22", len(recs), err)
	}
}
