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

// Unknown names a code the clock uses that has no name here; the code itself
// is always sent beside the name.
const Unknown = "unknown"

var states = map[int]string{
	0: "check_in", 1: "check_out", 2: "break_out", 3: "break_in", 4: "overtime_in", 5: "overtime_out",
}

// The verify codes of ZKTeco's attendance log. 3 and 4 are the
// password-or-card variants older firmware writes.
var verifies = map[int]string{
	0: "password", 1: "fingerprint", 2: "card", 3: "password", 4: "card", 15: "face", 25: "palm",
}

// State names a punch's state code: what the user pressed (check in, break
// out, ...).
func State(code int) string { return named(states, code) }

// Verify names how the clock verified the user.
func Verify(code int) string { return named(verifies, code) }

func named(names map[int]string, code int) string {
	if n, ok := names[code]; ok {
		return n
	}
	return Unknown
}
