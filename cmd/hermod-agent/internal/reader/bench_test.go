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

// chunks is a device that sends the same chunk n times, then closes.
type chunks struct {
	chunk []byte
	n     int
}

func (c *chunks) Read(p []byte) (int, error) {
	if c.n == 0 {
		return 0, io.EOF
	}
	c.n--
	return copy(p, c.chunk), nil
}

func (c *chunks) Close() error { return nil }

// BenchmarkReadConn is a serial line's whole per-chunk cost in the agent:
// the read, the framing and handing each record on, per 4 KiB chunk of
// 40-byte lines.
func BenchmarkReadConn(b *testing.B) {
	var buf bytes.Buffer
	for buf.Len()+40 <= 4096 {
		buf.WriteString("0123456789012345678901234567890123456\r\n")
	}
	f := &pb.Framing{Kind: pb.FramingKind_FRAMING_KIND_LINE}
	records := 0
	cfg := Config{Framing: f, Emit: func([]byte, string, time.Time) { records++ }}
	b.ReportAllocs()
	b.SetBytes(int64(buf.Len()))
	b.ResetTimer()
	fr, err := framing.New(f)
	if err != nil {
		b.Fatal(err)
	}
	_, _ = readConn(context.Background(), &chunks{chunk: buf.Bytes(), n: b.N}, "/dev/ttyUSB0", fr, &cfg)
}
