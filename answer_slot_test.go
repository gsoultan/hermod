// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package hermod

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func TestWriteReportingReturnsWhatTheWriteReported(t *testing.T) {
	got, err := WriteReporting(t.Context(), nil, func(ctx context.Context, _ Message) error {
		slot := AnswerTo(ctx)
		slot.Set("id", "abc")
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() { slot.Add("written", 1) })
		}
		wg.Wait()
		return nil
	})
	if err != nil || got["id"] != "abc" || got["written"] != int64(8) {
		t.Errorf("got %v, %v", got, err)
	}

	boom := errors.New("boom")
	if got, err := WriteReporting(t.Context(), nil, func(context.Context, Message) error { return boom }); got != nil || !errors.Is(err, boom) {
		t.Errorf("a failed write answered %v, %v", got, err)
	}
}

// A plain write has no slot, and reporting to it costs nothing.
func TestReportingWithoutASlotDoesNothing(t *testing.T) {
	slot := AnswerTo(t.Context())
	slot.Set("id", 1)
	slot.Add("n", 1)
	if slot != nil {
		t.Error("a plain context has a slot")
	}
}

func BenchmarkReportWithoutSlot(b *testing.B) {
	ctx := b.Context()
	b.ReportAllocs()
	for b.Loop() {
		AnswerTo(ctx).Add("written", 1)
	}
}
