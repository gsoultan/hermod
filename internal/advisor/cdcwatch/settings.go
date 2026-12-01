// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package cdcwatch

import (
	"context"
	"encoding/json"
	"time"
)

// SettingsKey is where the watcher's settings are saved.
const SettingsKey = "cdc_watch_settings"

// Settings are what Settings › Notifications says about change capture
// warnings. The zero value is the default: on, an hour, 10 GB, 5 minutes.
// "Off" rather than "on" so that an install with nothing saved is watched.
type Settings struct {
	Off             bool `json:"off"`
	StaleMinutes    int  `json:"stale_minutes"`
	WarnGB          int  `json:"warn_gb"`
	IntervalMinutes int  `json:"interval_minutes"`
}

// Bounds keep a typo from scanning every database every second or never.
const (
	minInterval = time.Minute
	maxInterval = 24 * time.Hour
)

// Interval is how often the watcher checks.
func (s Settings) Interval() time.Duration {
	if s.IntervalMinutes <= 0 {
		return 5 * time.Minute
	}
	return min(max(time.Duration(s.IntervalMinutes)*time.Minute, minInterval), maxInterval)
}

// Thresholds are the settings as an assessment reads them.
func (s Settings) Thresholds() Thresholds {
	t := DefaultThresholds()
	if s.StaleMinutes > 0 {
		t.StaleAfter = time.Duration(s.StaleMinutes) * time.Minute
	}
	if s.WarnGB > 0 {
		t.WarnBytes = int64(s.WarnGB) << 30
	}
	return t
}

// Filled is s with every zero replaced by its default, for showing.
func (s Settings) Filled() Settings {
	t := s.Thresholds()
	s.StaleMinutes = int(t.StaleAfter / time.Minute)
	s.WarnGB = int(t.WarnBytes >> 30)
	s.IntervalMinutes = int(s.Interval() / time.Minute)
	return s
}

// SettingReader reads one saved setting.
type SettingReader interface {
	GetSetting(ctx context.Context, key string) (string, error)
}

// LoadSettings reads the saved settings. Nothing saved, or something
// unreadable, gives the defaults: a missed warning is the worse mistake.
func LoadSettings(ctx context.Context, r SettingReader) Settings {
	var s Settings
	if r == nil {
		return s
	}
	raw, err := r.GetSetting(ctx, SettingsKey)
	if err != nil || raw == "" {
		return s
	}
	if json.Unmarshal([]byte(raw), &s) != nil {
		return Settings{}
	}
	return s
}
