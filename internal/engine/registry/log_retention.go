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
func globalLogRetentionDays(ctx context.Context, store storage.Storage) int {
	return platformRetentionDays(ctx, store, "logs_retention_days", defaultLogRetentionDays)
}

// platformRetentionDays reads one number of days from the settings saved in
// Settings > Platform. Anything missing, malformed or negative is the
// fallback rather than 0: a typo must neither stop a purge nor delete
// everything.
func platformRetentionDays(ctx context.Context, store storage.Storage, field string, fallback int) int {
	raw, err := store.GetSetting(ctx, "notification_settings")
	if err != nil || raw == "" {
		return fallback
	}
	var s map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &s) != nil {
		return fallback
	}
	var days *int
	if json.Unmarshal(s[field], &days) != nil || days == nil || *days < 0 {
		return fallback
	}
	return *days
}
