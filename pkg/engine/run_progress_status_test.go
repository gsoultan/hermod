// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package engine

import (
	"testing"
	"time"

	"github.com/gsoultan/hermod/pkg/engine/telemetry"
)

// The canvas follows a run from the status frame. Before the run record was
// on it, a frame carried only lifetime counters, and a cron run looked like
// nothing happening.
func TestStatusCarriesTheRunInProgressAndThenTheLastRun(t *testing.T) {
	eng := NewEngine(nil, nil, nil)
	if got := eng.GetStatus().Run; got != nil {
		t.Fatalf("run before any = %+v, want nil", got)
	}

	now := time.Now()
	rec := eng.Runs().Begin("msg-1", now)
	rec.StepStarted("lookup", now)

	got := eng.GetStatus().Run
	if got == nil || got.Status != telemetry.RunRunning || got.Steps["lookup"].State != telemetry.StepRunning {
		t.Fatalf("run in progress = %+v", got)
	}

	rec.StepDone("lookup", now, time.Millisecond, nil, 1)
	rec.Finish(now.Add(time.Second), false)
	if got := eng.GetStatus().Run; got == nil || got.Status != telemetry.RunSucceeded {
		t.Fatalf("last run = %+v, want succeeded", got)
	}
}
