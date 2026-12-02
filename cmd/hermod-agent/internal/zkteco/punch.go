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

import "time"

// Punch is one attendance record: who, when, how they verified and what they
// punched. Codes are as the device stores them; naming them is left to the
// server, since verify codes differ between firmware.
type Punch struct {
	// UID is the device's internal user number. Old firmware stores only
	// this; current firmware stores UserID too.
	UID int
	// UserID is the user's PIN as shown on the device. Empty when the record
	// holds only the UID.
	UserID string
	// Time is the device's wall clock, in UTC as a carrier: the device keeps
	// no time zone.
	Time time.Time
	// Verify is how the user verified (fingerprint, card, face...).
	Verify int
	// State is the punch state: 0 check in, 1 check out, 2 break out,
	// 3 break in, 4 overtime in, 5 overtime out.
	State int
	// WorkCode is the work code entered with the punch, when the firmware
	// records one.
	WorkCode int
}
