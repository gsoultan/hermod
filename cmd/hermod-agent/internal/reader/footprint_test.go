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
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/gsoultan/hermod/cmd/hermod-agent/internal/framing"
	pb "github.com/gsoultan/hermod/pkg/agent/proto"
)

// Every read from a device used to allocate a fresh 4 KiB buffer, however
// few bytes arrived (a serial line delivers a handful at a time), and every
// chunk on an idle-gap line allocated a new timer. Reading must cost the
// device's buffers once per connection, not per read.
func TestReadingAllocatesPerConnectionNotPerRead(t *testing.T) {
	var line bytes.Buffer
	for line.Len()+40 <= 4096 {
		line.WriteString("0123456789012345678901234567890123456\r\n")
	}
	f := &pb.Framing{Kind: pb.FramingKind_FRAMING_KIND_LINE, IdleMs: 1000}
	n := testing.AllocsPerRun(5, func() {
		fr, _ := framing.New(f)
		cfg := Config{Framing: f, Emit: func([]byte, string, time.Time) {}}
		_, _ = readConn(context.Background(), &chunks{chunk: line.Bytes(), n: 200}, "/dev/ttyUSB0", fr, &cfg)
	})
	// What is left is the connection's setup and the records themselves,
	// which outlive the read and share an 8 KiB slab: about one allocation
	// per two reads. 200 reads of 102 records each used to be over 20,000,
	// and 900 after framing stopped allocating per record.
	if n > 150 {
		t.Fatalf("200 reads allocate %.0f times; want under one per read", n)
	}
}

// A device read as one record per read (a hidraw node) hands its buffer on
// as the record; since the buffer is now reused, the record must be a copy.
func TestPerReadRecordsAreNotOverwrittenByTheNextRead(t *testing.T) {
	src := &sequence{reads: [][]byte{[]byte("first"), []byte("second"), []byte("third")}}
	var got [][]byte
	cfg := Config{Framing: &pb.Framing{}, PerRead: true, Emit: func(raw []byte, _ string, _ time.Time) { got = append(got, raw) }}
	fr, _ := framing.New(cfg.Framing)
	_, _ = readConn(context.Background(), src, "hidraw0", fr, &cfg)
	if len(got) != 3 || string(got[0]) != "first" || string(got[1]) != "second" || string(got[2]) != "third" {
		t.Fatalf("records = %q", got)
	}
}

type sequence struct{ reads [][]byte }

func (s *sequence) Read(p []byte) (int, error) {
	if len(s.reads) == 0 {
		return 0, io.EOF
	}
	n := copy(p, s.reads[0])
	s.reads = s.reads[1:]
	return n, nil
}

func (s *sequence) Close() error { return nil }
