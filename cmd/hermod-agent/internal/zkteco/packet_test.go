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
	"bytes"
	"encoding/hex"
	"testing"
	"time"
)

func TestPacketEncodesConnectAsDevicesExpect(t *testing.T) {
	// The connect packet every ZKTeco client sends first: command 1000,
	// session 0, reply 0. Its checksum is the 16-bit one's complement sum.
	got := encodePacket(cmdConnect, 0, 0, nil)
	want, _ := hex.DecodeString("e80317fc00000000")
	if !bytes.Equal(got, want) {
		t.Fatalf("connect packet = %x, want %x", got, want)
	}
}

func TestPacketRoundTrips(t *testing.T) {
	raw := encodePacket(cmdOptionsRead, 0x1234, 7, []byte("~SerialNumber\x00"))
	p, err := decodePacket(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.command != cmdOptionsRead || p.session != 0x1234 || p.reply != 7 || string(p.data) != "~SerialNumber\x00" {
		t.Fatalf("decoded %+v", p)
	}
}

func TestPacketRefusesAShortHeader(t *testing.T) {
	if _, err := decodePacket([]byte{1, 2, 3}); err == nil {
		t.Fatal("a 3-byte packet was accepted")
	}
}

func TestChecksumFoldsCarries(t *testing.T) {
	// 0xffff + 0x0001 overflows 16 bits; the carry is added back in, so the
	// sum is 0x0001 and the checksum its complement.
	if got := checksum([]byte{0xff, 0xff, 0x01, 0x00}); got != 0xfffe {
		t.Fatalf("checksum = %#04x, want 0xfffe", got)
	}
	// An odd length adds the last byte on its own.
	if got := checksum([]byte{0x01, 0x00, 0x02}); got != ^uint16(3) {
		t.Fatalf("odd checksum = %#04x", got)
	}
}

func TestCommKeyScramblesKeyAndSession(t *testing.T) {
	// Worked by hand from the documented steps: reverse the key's 32 bits,
	// add the session id, XOR the little-endian bytes with "ZKSO", swap the
	// two 16-bit halves, then XOR with the tick byte (50) and put the tick
	// byte in the third place.
	cases := []struct {
		key     uint32
		session uint16
		want    string
	}{
		{0, 0, "617d3279"},
		{1, 1, "61fd3279"},
	}
	for _, c := range cases {
		if got := hex.EncodeToString(commKey(c.key, c.session)); got != c.want {
			t.Errorf("commKey(%d, %d) = %s, want %s", c.key, c.session, got, c.want)
		}
	}
}

func TestDecodeTimeReadsTheDeviceEncoding(t *testing.T) {
	want := time.Date(2026, 12, 2, 8, 57, 13, 0, time.UTC)
	if got := decodeTime(encodeTime(want)); !got.Equal(want) {
		t.Fatalf("round trip = %v, want %v", got, want)
	}
	// Seconds since 2000 counted with 31-day months and 12-month years.
	n := uint32(((26*12+11)*31+1)*86400 + (8*60+57)*60 + 13)
	if got := decodeTime(n); !got.Equal(want) {
		t.Fatalf("decodeTime(%d) = %v, want %v", n, got, want)
	}
}

func TestDecodeShortTimeReadsSixBytes(t *testing.T) {
	got, ok := decodeShortTime([]byte{26, 12, 2, 8, 57, 13})
	if !ok || !got.Equal(time.Date(2026, 12, 2, 8, 57, 13, 0, time.UTC)) {
		t.Fatalf("got %v %v", got, ok)
	}
	if _, ok := decodeShortTime([]byte{26, 13, 2, 8, 57, 13}); ok {
		t.Fatal("month 13 was accepted")
	}
}
