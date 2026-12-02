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
	"errors"
	"fmt"
)

// agentRecord is a punch as hermod-agent sends it
// (cmd/hermod-agent/internal/reader/zkteco.go): raw codes, wall-clock time.
type agentRecord struct {
	Type       string `json:"type"`
	DeviceSN   string `json:"device_sn"`
	UID        int    `json:"uid"`
	UserID     string `json:"user_id"`
	Name       string `json:"name"`
	Time       string `json:"time"`
	VerifyCode int    `json:"verify_code"`
	StateCode  int    `json:"state_code"`
	WorkCode   int    `json:"work_code"`
}

// FromAgent reads a punch hermod-agent sent from a clock.
func FromAgent(raw []byte) (Attendance, error) {
	var r agentRecord
	if err := json.Unmarshal(raw, &r); err != nil {
		return Attendance{}, fmt.Errorf("zkteco: agent record: %w", err)
	}
	if r.Type != "attendance" || r.Time == "" {
		return Attendance{}, errors.New("zkteco: the agent record is not a punch")
	}
	return Attendance{DeviceSN: r.DeviceSN, UID: r.UID, UserID: r.UserID, Name: r.Name, LocalTime: r.Time,
		VerifyCode: r.VerifyCode, StateCode: r.StateCode, WorkCode: r.WorkCode}, nil
}
