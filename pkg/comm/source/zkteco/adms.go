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
	"strconv"
	"strings"
	"time"
)

// admsTime is how an ADMS upload writes a punch's time.
const admsTime = "2006-01-02 15:04:05"

// ParseAttLog reads the body of an ADMS ATTLOG upload: one punch per line,
// tab-separated as PIN, time, state, verify, work code and reserved fields.
// It returns the punches and how many non-empty lines it could not read.
func ParseAttLog(serial string, body []byte) ([]Attendance, int) {
	var out []Attendance
	bad := 0
	for line := range strings.Lines(string(body)) {
		line = strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(line) == "" {
			continue
		}
		a, ok := attLogLine(serial, line)
		if !ok {
			bad++
			continue
		}
		out = append(out, a)
	}
	return out, bad
}

func attLogLine(serial, line string) (Attendance, bool) {
	f := strings.Split(line, "\t")
	if len(f) < 2 || strings.TrimSpace(f[0]) == "" {
		return Attendance{}, false
	}
	at, err := time.Parse(admsTime, strings.TrimSpace(f[1]))
	if err != nil {
		return Attendance{}, false
	}
	return Attendance{DeviceSN: serial, UserID: strings.TrimSpace(f[0]), LocalTime: at.Format(WallClock),
		StateCode: field(f, 2), VerifyCode: field(f, 3), WorkCode: field(f, 4)}, true
}

// field is the number in f[i]; 0 when it is missing or not a number, which
// is what the clock writes for "none".
func field(f []string, i int) int {
	if i >= len(f) {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(f[i]))
	return n
}

// ParseUsers reads the user records of an ADMS OPERLOG upload and returns
// each named user's name by PIN. Every other field of a user line, and every
// other kind of line (fingerprint and face templates, operation records), is
// dropped here: a password, a card number or a biometric template is never
// kept.
func ParseUsers(body []byte) map[string]string {
	users := map[string]string{}
	for line := range strings.Lines(string(body)) {
		rest, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "USER ")
		if !ok {
			continue
		}
		var pin, name string
		for kv := range strings.SplitSeq(rest, "\t") {
			k, v, _ := strings.Cut(kv, "=")
			switch strings.TrimSpace(k) {
			case "PIN":
				pin = strings.TrimSpace(v)
			case "Name":
				name = strings.TrimSpace(v)
			}
		}
		if pin != "" && name != "" {
			users[pin] = name
		}
	}
	return users
}
