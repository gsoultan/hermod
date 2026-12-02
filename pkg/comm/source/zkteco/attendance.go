// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".


// Package zkteco turns ZKTeco attendance punches into JSON: the ones a
// hermod-agent reads from a clock over port 4370, and the ones a clock in
// ADMS (push) mode sends to Hermod itself.
package zkteco

import (
	"fmt"
	"time"
)

// WallClock is how a punch's time arrives: the clock's own wall time, with
// no zone.
const WallClock = "2006-01-02T15:04:05"

// Attendance is one punch as the clock recorded it.
type Attendance struct {
	DeviceSN string
	UserID   string
	// Name is the user's name when it is known.
	Name string
	// UID is the clock's internal user number; 0 when the clock did not say.
	UID        int
	LocalTime  string
	StateCode  int
	VerifyCode int
	WorkCode   int
}

// ID is the punch's identity: the same punch read twice has the same ID.
func (a Attendance) ID() string {
	return a.DeviceSN + ":" + a.UserID + ":" + a.LocalTime
}

// Body is the punch as a JSON object, its time placed in loc (UTC when nil)
// and its codes named.
func (a Attendance) Body(loc *time.Location) (map[string]any, error) {
	if loc == nil {
		loc = time.UTC
	}
	at, err := time.ParseInLocation(WallClock, a.LocalTime, loc)
	if err != nil {
		return nil, fmt.Errorf("zkteco: punch time %q: %w", a.LocalTime, err)
	}
	body := map[string]any{
		"type": "attendance", "device_sn": a.DeviceSN, "user_id": a.UserID, "uid": a.UID,
		"time": at.Format(time.RFC3339), "state": State(a.StateCode), "state_code": a.StateCode,
		"verify": Verify(a.VerifyCode), "verify_code": a.VerifyCode, "work_code": a.WorkCode,
	}
	if a.Name != "" {
		body["name"] = a.Name
	}
	return body, nil
}
