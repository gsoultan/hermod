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

// A chunk as a serial port or socket delivers it: 4 KiB holding many short
// records. Framing runs on every byte a device sends.

func chunkOf(rec []byte, sep []byte) []byte {
	var b bytes.Buffer
	for b.Len()+len(rec)+len(sep) <= 4096 {
		b.Write(rec)
		b.Write(sep)
	}
	return b.Bytes()
}

func benchFeed(b *testing.B, f *pb.Framing, chunk []byte) {
	fr, err := New(f)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(chunk)))
	for b.Loop() {
		_ = fr.Feed(chunk)
	}
}

func BenchmarkFeedLine(b *testing.B) {
	benchFeed(b, &pb.Framing{Kind: pb.FramingKind_FRAMING_KIND_LINE}, chunkOf(bytes.Repeat([]byte("x"), 38), []byte("\r\n")))
}

func BenchmarkFeedDelimiter(b *testing.B) {
	benchFeed(b, &pb.Framing{Kind: pb.FramingKind_FRAMING_KIND_DELIMITER, Delimiter: []byte{0x03}}, chunkOf(bytes.Repeat([]byte("x"), 39), []byte{0x03}))
}

func BenchmarkFeedFixed(b *testing.B) {
	benchFeed(b, &pb.Framing{Kind: pb.FramingKind_FRAMING_KIND_FIXED_LENGTH, Length: 16}, chunkOf(bytes.Repeat([]byte("x"), 16), nil))
}

func BenchmarkFeedLengthPrefix(b *testing.B) {
	benchFeed(b, &pb.Framing{Kind: pb.FramingKind_FRAMING_KIND_LENGTH_PREFIX, PrefixSize: 1}, chunkOf(append([]byte{15}, bytes.Repeat([]byte("x"), 15)...), nil))
}

func BenchmarkFeedStartEnd(b *testing.B) {
	benchFeed(b, &pb.Framing{Kind: pb.FramingKind_FRAMING_KIND_START_END, StartBytes: []byte{0x02}, EndBytes: []byte{0x03}}, chunkOf(append([]byte{0x02}, bytes.Repeat([]byte("x"), 30)...), []byte{0x03}))
}
