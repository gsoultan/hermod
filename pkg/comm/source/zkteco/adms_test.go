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
	"strings"
	"testing"
)

func TestParseAttLogReadsEachPunchLine(t *testing.T) {
	body := "1024\t2026-12-02 08:57:13\t0\t15\t0\t0\t0\r\n" +
		"7\t2026-12-02 17:01:00\t1\t1\n" +
		"\n" +
		"broken line\n" +
		"8\tnot a time\t0\t1\t0\n"
	got, bad := ParseAttLog("SN1", []byte(body))
	if len(got) != 2 || bad != 2 {
		t.Fatalf("punches = %+v, bad = %d", got, bad)
	}
	want := Attendance{DeviceSN: "SN1", UserID: "1024", LocalTime: "2026-12-02T08:57:13", StateCode: 0, VerifyCode: 15}
	if got[0] != want {
		t.Errorf("first = %+v, want %+v", got[0], want)
	}
	if got[1].UserID != "7" || got[1].StateCode != 1 || got[1].VerifyCode != 1 || got[1].WorkCode != 0 {
		t.Errorf("second = %+v", got[1])
	}
}

// OPERLOG carries user records next to fingerprint and face templates. Only a
// user's PIN and name are read; passwords, cards and templates never leave
// the parser.
func TestParseUsersKeepsOnlyPINAndName(t *testing.T) {
	body := "USER PIN=1024\tName=Siti Rahma\tPri=0\tPasswd=4321\tCard=[A1B2C3]\tGrp=1\n" +
		"FP PIN=1024\tFID=6\tSize=1184\tValid=1\tTMP=SecretTemplateBytes\n" +
		"FACE PIN=1024\tFID=0\tTMP=MoreSecret\n" +
		"USER PIN=7\tName=\tPri=14\n" +
		"OPLOG 4\t0\t2026-12-02 08:00:00\t0\t0\t0\t0\n"
	users := ParseUsers([]byte(body))
	if len(users) != 1 || users["1024"] != "Siti Rahma" {
		t.Fatalf("users = %v", users)
	}
	for _, v := range users {
		if strings.Contains(v, "4321") || strings.Contains(v, "Secret") || strings.Contains(v, "A1B2C3") {
			t.Fatalf("a credential reached the users: %v", users)
		}
	}
}
