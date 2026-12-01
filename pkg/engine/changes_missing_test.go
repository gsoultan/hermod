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
	"context"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/buffer"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
)

type gapSource struct {
	statusMockSource
	gap *hermod.ChangesMissing
}

func (g *gapSource) Read(ctx context.Context) (hermod.Message, error) { return nil, g.gap }

// A source whose log moved on past the last change read must not look like
// a source that is briefly down: "reconnecting" told nobody that changes
// were lost, and reconnecting cannot bring them back. The engine says
// which changes are missing and keeps the flow from reading on.
func TestASourceGapIsReportedNotRetriedAsAnOutage(t *testing.T) {
	gap := &hermod.ChangesMissing{Engine: "sqlserver", Table: "dbo.orders", LastRead: "0A", OldestKept: "0F", Cause: "cleanup"}
	eng := NewEngine(&gapSource{gap: gap}, []hermod.Sink{&statusMockSink{}}, buffer.NewRingBuffer(10))
	eng.SetIDs("wf-1", "src-1", []string{"snk-1"})
	eng.SetConfig(Config{ReconnectInterval: 10 * time.Millisecond, StatusInterval: 50 * time.Millisecond})

	updates := make(chan telemetry.StatusUpdate, 256)
	eng.SetOnStatusChange(func(u telemetry.StatusUpdate) {
		select {
		case updates <- u:
		default:
		}
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go eng.Start(ctx)

	deadline := time.After(3 * time.Second)
	for {
		select {
		case u := <-updates:
			if u.EngineStatus != StatusChangesMissing {
				continue
			}
			if u.ChangesMissing == nil || u.ChangesMissing.OldestKept != "0F" {
				t.Fatalf("status %q carries gap %+v", u.EngineStatus, u.ChangesMissing)
			}
			// The health check pings the source, which answers, and used to
			// set "running" again every tick: the alert would repeat and the
			// flow would look fine between ticks.
			time.Sleep(300 * time.Millisecond)
			if got := eng.GetStatus().EngineStatus; got != StatusChangesMissing {
				t.Fatalf("after health checks the status is %q, want %q", got, StatusChangesMissing)
			}
			return
		case <-deadline:
			t.Fatalf("the engine never reported %q", StatusChangesMissing)
		}
	}
}
