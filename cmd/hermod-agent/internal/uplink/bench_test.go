// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package uplink

import (
	"testing"

	"github.com/gsoultan/hermod/cmd/hermod-agent/internal/spool"
	pb "github.com/gsoultan/hermod/pkg/agent/proto"
)

// discardStream is a stream whose Send costs nothing, so a benchmark of
// sendBatch measures the agent's work and not the network's.
type discardStream struct {
	stream
	sent int
}

func (d *discardStream) Send(*pb.ConnectRequest) error { d.sent++; return nil }

// BenchmarkSendBatch is the cost of turning 256 spooled records into one
// message, the uplink's whole per-record work, as a session does it: one
// outbox reused batch after batch.
func BenchmarkSendBatch(b *testing.B) {
	sp, err := spool.Open(b.TempDir(), spool.Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = sp.Close() }()
	recs := make([]spool.Record, 256)
	for i := range recs {
		recs[i] = spool.Record{DeviceID: "usb:0403:6001:A10K", Port: "/dev/ttyUSB0", Raw: make([]byte, 64)}
	}
	const batches = 64
	for range batches {
		if _, err := sp.Append(recs); err != nil {
			b.Fatal(err)
		}
	}
	st := &discardStream{}
	var out outbox
	var cursor uint64
	b.ReportAllocs()
	for b.Loop() {
		next, err := out.send(st, sp, cursor, 256, 1<<20)
		if err != nil {
			b.Fatal(err)
		}
		cursor = next
		if cursor == batches*256 {
			cursor = 0
		}
	}
}
