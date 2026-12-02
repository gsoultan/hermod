// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package registry

import (
	"context"
	"encoding/json"

	"github.com/gsoultan/hermod/internal/storage"
)

// defaultLogRetentionDays is how long logs are kept when the administrator has
// not chosen: what the sweep has always done.
const defaultLogRetentionDays = 30

// globalLogRetentionDays is the "Log Retention (Days)" chosen in Settings >
// Platform, saved with the notification settings. 0 keeps logs forever.
//
// Nothing read it before, so every log was kept 30 days whatever was chosen.
// Anything missing or malformed falls back to 30 rather than to 0: a typo must
// neither stop the purge nor delete everything.
func globalLogRetentionDays(ctx context.Context, store storage.Storage) int {
	raw, err := store.GetSetting(ctx, "notification_settings")
	if err != nil || raw == "" {
		return defaultLogRetentionDays
	}
	var s struct {
		Days *int `json:"logs_retention_days"`
	}
	if json.Unmarshal([]byte(raw), &s) != nil || s.Days == nil || *s.Days < 0 {
		return defaultLogRetentionDays
	}
	return *s.Days
}
