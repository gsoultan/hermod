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
	"encoding/json"
	"net/url"
	"strings"
)

// settings reads the saved notification settings, or the zero value when there
// are none or they cannot be read.
func (s *Service) settings(ctx context.Context) NotificationSettings {
	s.mu.RLock()
	st := s.storage
	s.mu.RUnlock()
	if st == nil {
		return NotificationSettings{}
	}
	val, _ := st.GetSetting(ctx, "notification_settings")
	if val == "" {
		return NotificationSettings{}
	}
	var ns NotificationSettings
	if err := json.Unmarshal([]byte(val), &ns); err != nil {
		return NotificationSettings{}
	}
	return ns
}

// FailureAlerts reports whether to alert on failing messages and on their
// recovery. Both are on unless switched off; unreadable settings leave them
// on, since a missed alert is the worse mistake.
func (s *Service) FailureAlerts(ctx context.Context) (failing, recovered bool) {
	ns := s.settings(ctx)
	failing = !ns.FailureAlertsOff
	return failing, failing && !ns.RecoveryAlertsOff
}

// ErrorsLink is the address of one problem on Activity › Errors, or "" when
// no base URL is set.
func (s *Service) ErrorsLink(ctx context.Context, errorID string) string {
	ns := s.settings(ctx)
	base := strings.TrimRight(strings.TrimSpace(ns.BaseURL), "/")
	if base == "" {
		return ""
	}
	return base + "/activity?tab=errors&error=" + url.QueryEscape(errorID)
}
