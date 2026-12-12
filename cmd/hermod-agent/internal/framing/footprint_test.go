// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package framing

import (
	"bytes"
	"testing"

	pb "github.com/gsoultan/hermod/pkg/agent/proto"
)

// Framing used to allocate every record on its own and, for every record cut
// from a chunk, copy the rest of the chunk to the front of its buffer: 265
// allocations and a quadratic copy per 4 KiB of 16-byte records. On a Pi
// reading a busy line, that garbage was most of the agent's CPU.
func TestFeedDoesNotAllocatePerRecord(t *testing.T) {
	kinds := map[string]*pb.Framing{
		"line":      {Kind: pb.FramingKind_FRAMING_KIND_LINE},
		"delimiter": {Kind: pb.FramingKind_FRAMING_KIND_DELIMITER, Delimiter: []byte{'\n'}},
		"fixed":     {Kind: pb.FramingKind_FRAMING_KIND_FIXED_LENGTH, Length: 16},
	}
	chunk := bytes.Repeat([]byte("012345678901234\n"), 256)
	for name, f := range kinds {
		fr, err := New(f)
		if err != nil {
			t.Fatal(err)
		}
		_ = fr.Feed(chunk)
		if n := testing.AllocsPerRun(50, func() { _ = fr.Feed(chunk) }); n > 1 {
			t.Errorf("%s: Feed of 256 records allocates %.1f times; want at most 1", name, n)
		}
	}
}

// Records share a slab, so each must stay as it was through later feeds,
// and appending to one must not write into the next.
func TestRecordsFromASlabStayTheirOwn(t *testing.T) {
	fr, _ := New(&pb.Framing{Kind: pb.FramingKind_FRAMING_KIND_LINE})
	var kept [][]byte
	for i := range 2000 {
		for _, r := range fr.Feed([]byte{byte('a' + i%26), '\n'}) {
			kept = append(kept, r)
		}
	}
	first := kept[0]
	_ = append(first, 'X', 'Y')
	for i, r := range kept {
		if len(r) != 1 || r[0] != byte('a'+i%26) {
			t.Fatalf("record %d = %q, want %q", i, r, string(rune('a'+i%26)))
		}
	}
}
