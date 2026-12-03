// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package postgres

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/guard"
)

// panickingStream is a hub stream whose reader has a bug in it.
type panickingStream struct {
	*fakeStream
}

func (panickingStream) Read(context.Context) (hermod.Message, error) {
	panic("a bug in the shared-slot reader")
}

// The hub's reader runs on a goroutine of its own, outside every recover the
// engine has. A panic there ended the process, and with it every workflow on
// the worker, not only the ones sharing the slot. It must reach the workflows
// on the slot as an error instead, keep reaching them rather than leave a
// later read waiting on a reader that is gone, and the next workflow to join
// must get a hub that works.
func TestAPanicInTheSharedSlotReaderReachesItsWorkflowsAsAnError(t *testing.T) {
	r := &hubRegistry{hubs: map[string]*slotHub{}}
	var streams atomic.Int32
	newStream := func(hermod.Logger) hubStream {
		if streams.Add(1) == 1 {
			return panickingStream{newFakeStream()}
		}
		return newFakeStream()
	}
	join := func() *hubSubscription {
		t.Helper()
		sub, err := r.join(t.Context(), "db\x00slot", "pub", []string{"public.orders"}, nil, newStream, "")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { r.leave(sub) })
		return sub
	}

	sub := join()
	for range 2 {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		_, err := sub.read(ctx)
		cancel()
		if !guard.IsPanic(err) {
			t.Fatalf("read returned %v, want the reader's panic", err)
		}
	}

	join()
	if got := streams.Load(); got != 2 {
		t.Errorf("a workflow joining after the panic got the broken hub (%d streams opened, want 2)", got)
	}
}
