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
	"testing"
)

// The spool is on the path of every reading: a batch is appended and synced,
// read back to be sent, and acknowledged. These benchmarks hold the cost of
// each step, per record, to what the disk work needs.

func benchRecords(n int) []Record {
	recs := make([]Record, n)
	for i := range recs {
		recs[i] = Record{DeviceID: "usb:0403:6001:A10K", Port: "/dev/ttyUSB0", ReceivedAt: 1700000000000000000, Raw: make([]byte, 64)}
	}
	return recs
}

func BenchmarkAppend256(b *testing.B) {
	s, err := Open(b.TempDir(), Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	recs := benchRecords(256)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := s.Append(recs); err != nil {
			b.Fatal(err)
		}
	}
}

// backlog is how many records filled holds.
const backlog = 64 * 256

// filled is a spool holding backlog records, none acknowledged.
func filled(b *testing.B) *Spool {
	b.Helper()
	s, err := Open(b.TempDir(), Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = s.Close() })
	recs := benchRecords(256)
	for range backlog / 256 {
		if _, err := s.Append(recs); err != nil {
			b.Fatal(err)
		}
	}
	return s
}

func BenchmarkReadFrom256(b *testing.B) {
	s := filled(b)
	b.ReportAllocs()
	var after uint64
	for b.Loop() {
		recs, err := s.ReadFrom(after, 256)
		if err != nil {
			b.Fatal(err)
		}
		after = recs[len(recs)-1].Seq
		if after == backlog {
			after = 0
		}
	}
}

// BenchmarkStatsWithBacklog is what the uplink pays to look at the spool
// while a backlog waits, as it does before every batch it sends.
func BenchmarkStatsWithBacklog(b *testing.B) {
	s := filled(b)
	if err := s.Ack(8000); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = s.Stats()
	}
}

func BenchmarkAck(b *testing.B) {
	s := filled(b)
	b.ReportAllocs()
	var seq uint64
	for b.Loop() {
		seq++
		if seq > backlog {
			b.StopTimer()
			s = filled(b)
			seq = 1
			b.StartTimer()
		}
		if err := s.Ack(seq); err != nil {
			b.Fatal(err)
		}
	}
}
