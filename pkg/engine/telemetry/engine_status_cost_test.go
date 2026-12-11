// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package telemetry

import "testing"

// The source loop reads the engine status once per message to see whether it
// is reconnecting. It used GetStatus, which copies every sink's status into a
// fresh map, to read that one string: an allocation per message for nothing.
func TestReadingTheEngineStatusAllocatesNothing(t *testing.T) {
	s := NewStatusTracker()
	s.SetSourceStatus("running")
	s.SetEngineStatus("reconnecting:source")
	s.SetSinkStatus("a", "running")
	s.SetSinkStatus("b", "running")

	if src, eng := s.SourceAndEngineStatus(); src != "running" || eng != "reconnecting:source" {
		t.Fatalf("SourceAndEngineStatus() = %q, %q; want running, reconnecting:source", src, eng)
	}
	if got := testing.AllocsPerRun(100, func() { _, _ = s.SourceAndEngineStatus() }); got != 0 {
		t.Errorf("%.0f allocations to read two strings; want 0", got)
	}
}
