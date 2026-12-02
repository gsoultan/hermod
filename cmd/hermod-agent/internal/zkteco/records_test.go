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
	"encoding/binary"
	"slices"
	"testing"
	"time"
)

var punchAt = time.Date(2026, 12, 2, 8, 57, 13, 0, time.UTC)

// withTotal prefixes records with their total size, as the device does.
func withTotal(recs ...[]byte) []byte {
	body := slices.Concat(recs...)
	out := binary.LittleEndian.AppendUint32(nil, uint32(len(body)))
	return append(out, body...)
}

func fixed(s string, n int) []byte {
	b := make([]byte, n)
	copy(b, s)
	return b
}

// att40 is a punch as current firmware stores it: uid, 24-byte user id,
// verify type, time, punch state, 8 reserved bytes.
func att40(uid uint16, userID string, verify byte, at time.Time, state byte) []byte {
	b := binary.LittleEndian.AppendUint16(nil, uid)
	b = append(b, fixed(userID, 24)...)
	b = append(b, verify)
	b = binary.LittleEndian.AppendUint32(b, encodeTime(at))
	b = append(b, state)
	return append(b, make([]byte, 8)...)
}

func TestParsePunches40ByteRecords(t *testing.T) {
	data := withTotal(att40(7, "1024", 15, punchAt, 0), att40(8, "0311", 1, punchAt.Add(time.Minute), 1))
	got, err := parsePunches(data, 2)
	if err != nil {
		t.Fatal(err)
	}
	want := []Punch{
		{UID: 7, UserID: "1024", Time: punchAt, Verify: 15, State: 0},
		{UID: 8, UserID: "0311", Time: punchAt.Add(time.Minute), Verify: 1, State: 1},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestParsePunches16ByteRecords(t *testing.T) {
	b := binary.LittleEndian.AppendUint32(nil, 1188)
	b = binary.LittleEndian.AppendUint32(b, encodeTime(punchAt))
	b = append(b, 3, 1, 0, 0)
	b = binary.LittleEndian.AppendUint32(b, 42)
	got, err := parsePunches(withTotal(b), 1)
	if err != nil {
		t.Fatal(err)
	}
	want := Punch{UserID: "1188", Time: punchAt, Verify: 3, State: 1, WorkCode: 42}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestParsePunches8ByteRecordsCarryOnlyTheUID(t *testing.T) {
	// Old firmware stores the internal uid, not the user id; the reader maps
	// it with the user list when it has one.
	b := binary.LittleEndian.AppendUint16(nil, 12)
	b = append(b, 1)
	b = binary.LittleEndian.AppendUint32(b, encodeTime(punchAt))
	b = append(b, 4)
	got, err := parsePunches(withTotal(b), 1)
	if err != nil {
		t.Fatal(err)
	}
	want := Punch{UID: 12, Time: punchAt, Verify: 1, State: 4}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestParsePunchesEmptyAndTruncated(t *testing.T) {
	if got, err := parsePunches(nil, 0); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v %v", got, err)
	}
	// The device says 2 records but sends one and a half: the whole ones are
	// kept and the rest reported.
	data := withTotal(att40(7, "1024", 15, punchAt, 0), att40(8, "0311", 1, punchAt, 1))
	data = data[:len(data)-20]
	binary.LittleEndian.PutUint32(data, 80)
	got, err := parsePunches(data, 2)
	if err == nil || len(got) != 1 {
		t.Fatalf("truncated: kept %d, err %v", len(got), err)
	}
}

func TestParseUsersDropsPasswords(t *testing.T) {
	// 72-byte record: uid, privilege, 8-byte password, 24-byte name, card,
	// pad, 7-byte group, pad, 24-byte user id.
	u72 := binary.LittleEndian.AppendUint16(nil, 7)
	u72 = append(u72, 14)
	u72 = append(u72, fixed("secret", 8)...)
	u72 = append(u72, fixed("Siti Rahma", 24)...)
	u72 = binary.LittleEndian.AppendUint32(u72, 4455667)
	u72 = append(u72, 0)
	u72 = append(u72, fixed("1", 7)...)
	u72 = append(u72, 0)
	u72 = append(u72, fixed("1024", 24)...)
	got, err := parseUsers(withTotal(u72), 1)
	if err != nil {
		t.Fatal(err)
	}
	want := User{UID: 7, UserID: "1024", Name: "Siti Rahma", Privilege: 14, Card: 4455667, Group: "1"}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestParseUsers28And120ByteRecords(t *testing.T) {
	// 28 bytes: uid, privilege, 5-byte password, 8-byte name, card, pad,
	// group, time zone, user id as a number.
	u28 := binary.LittleEndian.AppendUint16(nil, 3)
	u28 = append(u28, 0)
	u28 = append(u28, fixed("123", 5)...)
	u28 = append(u28, fixed("Budi", 8)...)
	u28 = binary.LittleEndian.AppendUint32(u28, 0)
	u28 = append(u28, 0, 2, 0, 0)
	u28 = binary.LittleEndian.AppendUint32(u28, 311)
	got, err := parseUsers(withTotal(u28), 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := (User{UID: 3, UserID: "311", Name: "Budi", Group: "2"}); len(got) != 1 || got[0] != want {
		t.Fatalf("28: got %+v, want %+v", got, want)
	}

	// 120 bytes (NGTeco): first and last name apart.
	u120 := make([]byte, 120)
	binary.LittleEndian.PutUint16(u120, 9)
	copy(u120[3:], "pw")
	copy(u120[35:], "Andi")
	copy(u120[59:], "Wijaya")
	binary.LittleEndian.PutUint32(u120[83:], 77)
	copy(u120[96:], "0207")
	got, err = parseUsers(withTotal(u120), 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := (User{UID: 9, UserID: "0207", Name: "Andi Wijaya", Card: 77}); len(got) != 1 || got[0] != want {
		t.Fatalf("120: got %+v, want %+v", got, want)
	}
}

func TestParseEventReadsEachLayout(t *testing.T) {
	short := []byte{26, 12, 2, 8, 57, 13}
	ev32 := append(append(fixed("1024", 24), 15, 0), short...)
	ev36 := append(slices.Clone(ev32), 0, 0, 0, 0)
	ev52 := append(slices.Clone(ev32), make([]byte, 20)...)
	ev10 := append(binary.LittleEndian.AppendUint16(nil, 1024), 15, 0)
	ev10 = append(ev10, short...)
	want := Punch{UserID: "1024", Time: punchAt, Verify: 15, State: 0}
	for name, data := range map[string][]byte{"10": ev10, "32": ev32, "36": ev36, "52": ev52} {
		got := parseEvent(data)
		if len(got) != 1 || got[0] != want {
			t.Errorf("%s bytes: got %+v, want %+v", name, got, want)
		}
	}
	if got := parseEvent([]byte{1, 2, 3}); len(got) != 0 {
		t.Errorf("3 bytes: got %+v", got)
	}
}
