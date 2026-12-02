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
	"encoding/binary"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// tableBody returns a table's records: the data starts with their total
// size, which may claim more than arrived.
func tableBody(data []byte) ([]byte, error) {
	if len(data) < 4 {
		return nil, nil
	}
	total := int(binary.LittleEndian.Uint32(data))
	body := data[4:]
	if total > len(body) {
		return body, fmt.Errorf("zkteco: the device announced %d bytes and sent %d", total, len(body))
	}
	return body[:total], nil
}

// recordSize picks the record layout from the total size and the count the
// device reported, falling back to the first known size that divides it.
func recordSize(total, count int, known ...int) int {
	if count > 0 && total%count == 0 {
		if n := total / count; slices.Contains(known, n) {
			return n
		}
	}
	for _, n := range known {
		if total%n == 0 {
			return n
		}
	}
	return known[0]
}

// attPrefix is a marker some firmware puts before a 40-byte record.
var attPrefix = []byte("\xff255\x00\x00\x00\x00\x00")

// parsePunches reads the attendance log table. count is the number of
// records the device reported; it decides between the 8, 16 and 40-byte
// layouts. Whole records before a truncation are returned with the error.
func parsePunches(data []byte, count int) ([]Punch, error) {
	body, err := tableBody(data)
	if len(body) == 0 {
		return nil, err
	}
	announced := int(binary.LittleEndian.Uint32(data))
	size := recordSize(announced, count, 40, 16, 8)
	out := make([]Punch, 0, len(body)/size)
	for {
		if size == 40 && bytes.HasPrefix(body, attPrefix) {
			body = body[len(attPrefix):]
		}
		if len(body) < size {
			break
		}
		out = append(out, punchRecord(body[:size]))
		body = body[size:]
	}
	if err == nil && len(body) > 0 {
		err = fmt.Errorf("zkteco: %d bytes left after the last whole record", len(body))
	}
	return out, err
}

func punchRecord(r []byte) Punch {
	le := binary.LittleEndian
	switch len(r) {
	case 8:
		return Punch{UID: int(le.Uint16(r)), Verify: int(r[2]), Time: decodeTime(le.Uint32(r[3:])), State: int(r[7])}
	case 16:
		return Punch{UserID: strconv.FormatUint(uint64(le.Uint32(r)), 10), Time: decodeTime(le.Uint32(r[4:])),
			Verify: int(r[8]), State: int(r[9]), WorkCode: int(le.Uint32(r[12:]))}
	default:
		return Punch{UID: int(le.Uint16(r)), UserID: cString(r[2:26]), Verify: int(r[26]),
			Time: decodeTime(le.Uint32(r[27:])), State: int(r[31])}
	}
}

// parseUsers reads the user table in its 28, 72 or 120-byte layout. The
// password field is skipped.
func parseUsers(data []byte, count int) ([]User, error) {
	body, err := tableBody(data)
	if len(body) == 0 {
		return nil, err
	}
	size := recordSize(int(binary.LittleEndian.Uint32(data)), count, 72, 28, 120)
	out := make([]User, 0, len(body)/size)
	for len(body) >= size {
		out = append(out, userRecord(body[:size]))
		body = body[size:]
	}
	if err == nil && len(body) > 0 {
		err = fmt.Errorf("zkteco: %d bytes left after the last whole user", len(body))
	}
	return out, err
}

func userRecord(r []byte) User {
	le := binary.LittleEndian
	u := User{UID: int(le.Uint16(r)), Privilege: int(r[2])}
	switch len(r) {
	case 28:
		u.Name = cString(r[8:16])
		u.Card = le.Uint32(r[16:])
		u.Group = strconv.Itoa(int(r[21]))
		u.UserID = strconv.FormatUint(uint64(le.Uint32(r[24:])), 10)
	case 120:
		u.Name = strings.TrimSpace(cString(r[35:59]) + " " + cString(r[59:83]))
		u.Card = le.Uint32(r[83:])
		u.UserID = cString(r[96:120])
	default:
		u.Name = cString(r[11:35])
		u.Card = le.Uint32(r[35:])
		u.Group = cString(r[40:47])
		u.UserID = cString(r[48:72])
	}
	return u
}

// parseEvent reads a live punch event. Its layout depends on the firmware
// and is told apart by length: a 16 or 32-bit user number, or a 24-byte user
// id, then verify type, punch state and a six-byte time, then padding.
func parseEvent(data []byte) []Punch {
	var out []Punch
	for len(data) >= 10 {
		var p Punch
		var rest []byte
		le := binary.LittleEndian
		switch n := len(data); {
		case n == 10 || n == 14:
			p.UserID = strconv.Itoa(int(le.Uint16(data)))
			rest = data[2:]
		case n == 12:
			p.UserID = strconv.FormatUint(uint64(le.Uint32(data)), 10)
			rest = data[4:]
		case n >= 32:
			p.UserID = cString(data[:24])
			rest = data[24:]
		default:
			return out
		}
		p.Verify, p.State = int(rest[0]), int(rest[1])
		at, ok := decodeShortTime(rest[2:8])
		if !ok {
			return out
		}
		p.Time = at
		out = append(out, p)
		data = data[eventSize(len(data)):]
	}
	return out
}

// eventSize is the length of one event in data of length n.
func eventSize(n int) int {
	switch {
	case n < 32:
		return n
	case n >= 52:
		return 52
	case n >= 37:
		return 37
	case n >= 36:
		return 36
	default:
		return 32
	}
}

// cString is a NUL-terminated field as text: UTF-8 when it is, otherwise
// Latin-1, as older firmware writes.
func cString(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	if utf8.Valid(b) {
		return strings.TrimSpace(string(b))
	}
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return strings.TrimSpace(string(r))
}
