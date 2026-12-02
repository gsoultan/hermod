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
	"encoding/json"
	"testing"
	"time"
)

func TestAttendanceNamesItsCodesAndPlacesItsTime(t *testing.T) {
	jakarta, _ := time.LoadLocation("Asia/Jakarta")
	p := Attendance{DeviceSN: "CN8R2134500127", UserID: "1024", Name: "Siti Rahma", UID: 7,
		LocalTime: "2026-12-02T08:57:13", StateCode: 0, VerifyCode: 15, WorkCode: 0}
	body, err := p.Body(jakarta)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(body)
	var got map[string]any
	_ = json.Unmarshal(b, &got)
	want := map[string]any{"type": "attendance", "device_sn": "CN8R2134500127", "user_id": "1024", "name": "Siti Rahma",
		"uid": float64(7), "time": "2026-12-02T08:57:13+07:00", "state": "check_in", "state_code": float64(0),
		"verify": "face", "verify_code": float64(15), "work_code": float64(0)}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v (%s)", k, got[k], v, b)
		}
	}
	if p.ID() != "CN8R2134500127:1024:2026-12-02T08:57:13" {
		t.Errorf("ID = %q", p.ID())
	}
}

// A clock with no time zone set is read as UTC, as the device settings say.
func TestAttendanceWithNoZoneIsUTC(t *testing.T) {
	body, err := Attendance{UserID: "1", LocalTime: "2026-12-02T08:57:13"}.Body(nil)
	if err != nil || body["time"] != "2026-12-02T08:57:13Z" {
		t.Fatalf("time = %v, %v", body["time"], err)
	}
	if _, ok := body["name"]; ok {
		t.Error("an unnamed punch has a name key")
	}
	if _, err := (Attendance{LocalTime: "yesterday"}).Body(nil); err == nil {
		t.Error("a time that is not a time was accepted")
	}
}

func TestCodesHaveNames(t *testing.T) {
	for code, want := range map[int]string{0: "check_in", 1: "check_out", 2: "break_out", 3: "break_in",
		4: "overtime_in", 5: "overtime_out", 9: "unknown"} {
		if got := State(code); got != want {
			t.Errorf("State(%d) = %q, want %q", code, got, want)
		}
	}
	for code, want := range map[int]string{0: "password", 1: "fingerprint", 2: "card", 15: "face", 25: "palm", 99: "unknown"} {
		if got := Verify(code); got != want {
			t.Errorf("Verify(%d) = %q, want %q", code, got, want)
		}
	}
}

func TestFromAgentReadsTheAgentsRecord(t *testing.T) {
	a, err := FromAgent([]byte(`{"type":"attendance","device_sn":"SN1","uid":7,"user_id":"1024","name":"Siti","time":"2026-12-02T08:57:13","verify_code":15,"state_code":1,"work_code":3}`))
	want := Attendance{DeviceSN: "SN1", UID: 7, UserID: "1024", Name: "Siti", LocalTime: "2026-12-02T08:57:13", VerifyCode: 15, StateCode: 1, WorkCode: 3}
	if err != nil || a != want {
		t.Fatalf("FromAgent = %+v, %v", a, err)
	}
	for _, bad := range []string{"nope", `{"type":"other"}`, `{"type":"attendance","user_id":"1"}`} {
		if _, err := FromAgent([]byte(bad)); err == nil {
			t.Errorf("FromAgent(%s) was accepted", bad)
		}
	}
}
