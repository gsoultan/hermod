// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package cron

import (
	"time"

	"github.com/robfig/cron/v3"
)

// NextRuns returns the next n times schedule fires after after, read with the
// parser the source schedules with (cron.New's standard one), so what the
// canvas counts down to is when the run actually starts.
//
// The source's own clock is the time zone of the process that runs it; a
// caller in another process passes its own and is right when the two agree.
func NextRuns(schedule string, after time.Time, n int) ([]time.Time, error) {
	sched, err := cron.ParseStandard(schedule)
	if err != nil {
		return nil, err
	}
	out := make([]time.Time, 0, n)
	for range n {
		after = sched.Next(after)
		if after.IsZero() {
			break
		}
		out = append(out, after)
	}
	return out, nil
}
