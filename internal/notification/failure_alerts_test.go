// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package notification

import (
	"context"
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
)

type settingStorage struct {
	storage.Storage
	value string
}

func (s *settingStorage) GetSetting(context.Context, string) (string, error) { return s.value, nil }

// The failing-messages alert is new and on by default: settings saved by an
// earlier release carry neither switch and must not read as "off".
func TestFailureAlertsAreOnUnlessSwitchedOff(t *testing.T) {
	for _, tc := range []struct {
		name               string
		saved              string
		failing, recovered bool
	}{
		{"nothing saved", "", true, true},
		{"saved before the switches existed", `{"telegram_token":"t","telegram_chat_id":"1"}`, true, true},
		{"failing off", `{"failure_alerts_off":true}`, false, false},
		{"recovery off", `{"recovery_alerts_off":true}`, true, false},
		{"unreadable", `{`, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewService(&settingStorage{value: tc.saved})
			failing, recovered := s.FailureAlerts(t.Context())
			if failing != tc.failing || recovered != tc.recovered {
				t.Fatalf("got failing=%v recovered=%v, want %v %v", failing, recovered, tc.failing, tc.recovered)
			}
		})
	}
}

func TestErrorsLinkPointsAtTheProblem(t *testing.T) {
	s := NewService(&settingStorage{value: `{"base_url":"https://hermod.example/"}`})
	if got := s.ErrorsLink(t.Context(), "abc"); got != "https://hermod.example/activity?tab=errors&error=abc" {
		t.Fatalf("got %q", got)
	}
	if got := NewService(&settingStorage{}).ErrorsLink(t.Context(), "abc"); got != "" {
		t.Fatalf("no base URL must give no link, got %q", got)
	}
}
