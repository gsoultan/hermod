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
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/buffer"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
)

// slotSource reads through replication slots, as a PostgreSQL CDC source does.
type slotSource struct {
	idleSource
	slots   []hermod.SlotLag
	pingErr error
}

func (s *slotSource) Ping(context.Context) error { return s.pingErr }
func (s *slotSource) GetLag(context.Context) (uint64, error) {
	var total uint64
	for _, l := range s.slots {
		total += l.Bytes
	}
	return total, nil
}
func (s *slotSource) SlotLags() []hermod.SlotLag { return s.slots }

// slotLagSeries is what a scrape shows for a workflow, by slot.
func slotLagSeries(t *testing.T, workflowID string) map[string]float64 {
	t.Helper()
	ch := make(chan prometheus.Metric, 1024)
	telemetry.PostgresSlotLag.Collect(ch)
	close(ch)
	out := map[string]float64{}
	for m := range ch {
		var d dto.Metric
		if err := m.Write(&d); err != nil {
			t.Fatal(err)
		}
		labels := map[string]string{}
		for _, l := range d.GetLabel() {
			labels[l.GetName()] = l.GetValue()
		}
		if labels["workflow_id"] == workflowID {
			out[labels["slot_name"]] = d.GetGauge().GetValue()
		}
	}
	return out
}

func slotLagRunner(t *testing.T, src hermod.Source, workflowID string) *Runner {
	t.Helper()
	eng := NewEngine(src, []hermod.Sink{&mockSink{}}, buffer.NewRingBuffer(8))
	eng.SetConfig(stallTestConfig(50 * time.Millisecond))
	eng.SetIDs(workflowID, "src", []string{"snk"})
	t.Cleanup(func() { telemetry.ForgetWorkflow(workflowID) })
	return &Runner{engine: eng, ctx: t.Context()}
}

// hermod_postgres_slot_lag_bytes was declared, documented by its help text
// and never set: a dashboard or alert built on it was always empty.
func TestHealthCheckPublishesTheLagOfEachSlot(t *testing.T) {
	src := &slotSource{slots: []hermod.SlotLag{{Slot: "orders", Bytes: 4096}, {Slot: "stock", Bytes: 7}}}
	r := slotLagRunner(t, src, "wf-slot-lag")
	r.checkHealth(time.Millisecond)
	got := slotLagSeries(t, "wf-slot-lag")
	if len(got) != 2 || got["orders"] != 4096 || got["stock"] != 7 {
		t.Fatalf("series %v, want orders 4096 and stock 7", got)
	}
}

// Two sources of one flow can use the same slot name on two servers. One
// series stands for both, so it shows the one further behind.
func TestSlotLagOfTheSameNameShowsTheWorst(t *testing.T) {
	src := &slotSource{slots: []hermod.SlotLag{{Slot: "hermod_slot", Bytes: 900}, {Slot: "hermod_slot", Bytes: 5}}}
	r := slotLagRunner(t, src, "wf-slot-same")
	r.checkHealth(time.Millisecond)
	if got := slotLagSeries(t, "wf-slot-same"); got["hermod_slot"] != 900 {
		t.Fatalf("series %v, want 900", got)
	}
}

// A gauge keeps its last value for ever. One left at "4 KB behind" while the
// database is down, or after the flow stopped, reads as a healthy flow while
// the slot grows.
func TestSlotLagIsNotLeftStale(t *testing.T) {
	t.Run("the source is unreachable", func(t *testing.T) {
		src := &slotSource{slots: []hermod.SlotLag{{Slot: "orders", Bytes: 4096}}}
		r := slotLagRunner(t, src, "wf-slot-down")
		r.checkHealth(time.Millisecond)
		src.pingErr = errors.New("connection refused")
		r.checkHealth(time.Millisecond)
		if got := slotLagSeries(t, "wf-slot-down"); len(got) != 0 {
			t.Fatalf("series %v after the source went away, want none", got)
		}
	})
	t.Run("the slot is no longer measured", func(t *testing.T) {
		src := &slotSource{slots: []hermod.SlotLag{{Slot: "orders", Bytes: 4096}, {Slot: "stock", Bytes: 1}}}
		r := slotLagRunner(t, src, "wf-slot-gone")
		r.checkHealth(time.Millisecond)
		src.slots = src.slots[:1]
		r.checkHealth(time.Millisecond)
		if got := slotLagSeries(t, "wf-slot-gone"); len(got) != 1 {
			t.Fatalf("series %v, want only orders", got)
		}
	})
	t.Run("the flow stopped", func(t *testing.T) {
		src := &slotSource{slots: []hermod.SlotLag{{Slot: "orders", Bytes: 4096}}}
		eng := slotLagRunner(t, src, "wf-slot-stop").engine
		cfg := eng.config
		cfg.StatusInterval = 5 * time.Millisecond
		eng.SetConfig(cfg)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- eng.Start(ctx) }()
		deadline := time.Now().Add(5 * time.Second)
		for len(slotLagSeries(t, "wf-slot-stop")) == 0 {
			if time.Now().After(deadline) {
				t.Fatal("a running flow published no slot lag")
			}
			time.Sleep(5 * time.Millisecond)
		}
		cancel()
		<-done
		if got := slotLagSeries(t, "wf-slot-stop"); len(got) != 0 {
			t.Fatalf("series %v after the flow stopped, want none", got)
		}
	})
}

// slowLagSource answers its first GetLag and then hangs in the next, whatever
// its context says, until released.
type slowLagSource struct {
	slotSource
	calls    atomic.Int32
	hanging  chan struct{}
	released chan struct{}
}

func (s *slowLagSource) GetLag(ctx context.Context) (uint64, error) {
	if s.calls.Add(1) == 2 {
		close(s.hanging)
		<-s.released
	}
	return s.slotSource.GetLag(ctx)
}

// Start does not wait for the health check, which can hang in the source. A
// check under way at the stop left the lag on the gauge after Start returned,
// and published it again when it finished.
func TestStoppedFlowPublishesNoSlotLagFromACheckStillUnderWay(t *testing.T) {
	const id = "wf-slot-late"
	src := &slowLagSource{
		slotSource: slotSource{slots: []hermod.SlotLag{{Slot: "orders", Bytes: 4096}}},
		hanging:    make(chan struct{}),
		released:   make(chan struct{}),
	}
	eng := slotLagRunner(t, src, id).engine
	cfg := eng.config
	cfg.StatusInterval = 5 * time.Millisecond
	eng.SetConfig(cfg)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- eng.Start(ctx) }()
	select {
	case <-src.hanging:
	case <-time.After(5 * time.Second):
		t.Fatal("the health check never measured the lag twice")
	}
	cancel()
	<-done
	got := slotLagSeries(t, id)
	close(src.released)
	if len(got) != 0 {
		t.Fatalf("series %v after the flow stopped, want none", got)
	}

	// The late check finishes, and publishes what it measured.
	eng.runner.wg.Wait()
	eng.runner.checkHealth(time.Millisecond)
	if got := slotLagSeries(t, id); len(got) != 0 {
		t.Fatalf("a late health check published %v for a stopped flow", got)
	}
}
