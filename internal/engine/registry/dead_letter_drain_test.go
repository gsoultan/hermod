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
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/factory"
	"github.com/gsoultan/hermod/internal/storage"
)

// Draining a workflow's dead letters replays what it has waiting on the Dead
// Letters page, and settles each one that is delivered, so the page and the
// destination agree on what went through. It is what Drain DLQ does, and what
// "replay dead letters on startup" does each time the workflow starts.

func drainRegistry(t *testing.T, out *pipeSink) (*Registry, *pipeDeadLetterStorage) {
	t.Helper()
	st := newPipeDeadLetterStorage()
	reg := NewRegistry(st)
	t.Cleanup(reg.Close)
	reg.SetFactories(nil, func(cfg factory.SinkConfig) (hermod.Sink, error) {
		if cfg.ID == "snk-1" {
			return out, nil
		}
		return nil, fmt.Errorf("no sink fixture for %q", cfg.ID)
	})
	return reg, st
}

func waiting(id, workflowID, nodeID string) storage.DeadLetter {
	d := failedAtFix()
	d.ID, d.WorkflowID, d.NodeID = id, workflowID, nodeID
	// A record of its own per dead letter, keyed as this release keeps them.
	// Two waiting rows with the same payload at the same node are copies of
	// one record, and a row with no key is one the registry's start-up sweep
	// folds into its group, concurrently with the test.
	d.Payload = []byte(`{"id":"ord-88412","total":"12.50","dead_letter":"` + id + `"}`)
	d.RecordKey = storage.DeadLetterRecordKey(d.Payload, d.Origin, nil)
	return d
}

func TestDrainingReplaysAndSettlesTheWorkflowsWaitingDeadLetters(t *testing.T) {
	out := &pipeSink{name: "out"}
	reg, st := drainRegistry(t, out)
	wf := replayWorkflow()
	wf.DeadLetters = true
	for _, d := range []storage.DeadLetter{
		waiting("dl-1", wf.ID, "fix"),
		waiting("dl-2", wf.ID, "fix"),
		waiting("dl-other", "wf-other", "fix"),
	} {
		_ = st.PutDeadLetter(t.Context(), d)
	}

	replayed, failed := reg.ReplayWaitingDeadLetters(t.Context(), wf, "drain")

	if replayed != 2 || failed != 0 {
		t.Fatalf("replayed %d, failed %d; want 2 and 0", replayed, failed)
	}
	if got := len(out.received()); got != 2 {
		t.Fatalf("the sink received %d messages, want 2", got)
	}
	for id, want := range map[string]storage.DeadLetterStatus{
		"dl-1": storage.DeadLetterReplayed, "dl-2": storage.DeadLetterReplayed, "dl-other": storage.DeadLetterQueued,
	} {
		if got := st.status(id); got != want {
			t.Errorf("%s is %q, want %q", id, got, want)
		}
	}
}

// A dead letter that cannot go through stays waiting, with the attempt in its
// history; the ones after it are still tried.
func TestDrainingLeavesWhatFailsWaitingAndCarriesOn(t *testing.T) {
	out := &pipeSink{name: "out"}
	reg, st := drainRegistry(t, out)
	wf := replayWorkflow()
	_ = st.PutDeadLetter(t.Context(), waiting("dl-gone", wf.ID, "a-node-since-removed"))
	_ = st.PutDeadLetter(t.Context(), waiting("dl-ok", wf.ID, "fix"))

	replayed, failed := reg.ReplayWaitingDeadLetters(t.Context(), wf, "drain")

	if replayed != 1 || failed != 1 {
		t.Fatalf("replayed %d, failed %d; want 1 and 1", replayed, failed)
	}
	if st.status("dl-gone") != storage.DeadLetterQueued || st.status("dl-ok") != storage.DeadLetterReplayed {
		t.Fatalf("dl-gone is %q, dl-ok is %q", st.status("dl-gone"), st.status("dl-ok"))
	}
	gone, _ := st.GetDeadLetter(t.Context(), "dl-gone")
	if last := gone.History[len(gone.History)-1]; last.Action != "replay_failed" {
		t.Fatalf("the failed attempt is not in the history: %+v", gone.History)
	}
}

// When the cause is still there every replay fails the same way, so a drain
// gives up after a few in a row instead of walking the whole queue.
func TestDrainingStopsAfterFailuresInARow(t *testing.T) {
	out := &pipeSink{name: "out"}
	reg, st := drainRegistry(t, out)
	wf := replayWorkflow()
	for i := range maxDrainFailuresInARow + 3 {
		_ = st.PutDeadLetter(t.Context(), waiting("dl-"+string(rune('a'+i)), wf.ID, "gone"))
	}

	_, failed := reg.ReplayWaitingDeadLetters(t.Context(), wf, "drain")

	if failed != maxDrainFailuresInARow {
		t.Fatalf("tried %d failing dead letters, want to stop at %d", failed, maxDrainFailuresInARow)
	}
}

// Drain DLQ runs in the background on the workflow as stored.
func TestDrainWorkflowDLQReplaysInTheBackground(t *testing.T) {
	out := &pipeSink{name: "out"}
	reg, st := drainRegistry(t, out)
	wf := replayWorkflow()
	wf.DeadLetters = true
	st.workflow = &wf
	_ = st.PutDeadLetter(t.Context(), waiting("dl-1", wf.ID, "fix"))

	if err := reg.DrainWorkflowDLQ(t.Context(), wf.ID); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(t, 10*time.Second, "the dead letter to be replayed", func() bool {
		return st.status("dl-1") == storage.DeadLetterReplayed
	}) {
		t.Fatal("Drain DLQ did not replay the waiting dead letter")
	}
}

// "Replay dead letters on startup" drains the workflow as it starts.
func TestAWorkflowReplaysItsDeadLettersWhenItStarts(t *testing.T) {
	st := newPipeDeadLetterStorage()
	reg := NewRegistry(st)
	t.Cleanup(reg.Close)
	sinks := map[string]*pipeSink{"snk-out": {name: "out"}}
	wf := filterWorkflow(true)
	wf.PrioritizeDLQ = true
	d := storage.DeadLetter{
		ID: "dl-start", WorkflowID: wf.ID, MessageID: "m-1", SinkID: "snk-out", Error: "connection refused",
		Payload: []byte(`{"keep":"yes"}`), Status: storage.DeadLetterQueued,
	}
	_ = st.PutDeadLetter(t.Context(), d)

	stop := startForeachPipeline(t, reg, wf, &twoRecordSource{sent: 2}, sinks)
	defer stop()

	if !waitUntil(t, 10*time.Second, "the dead letter to be replayed", func() bool {
		return st.status("dl-start") == storage.DeadLetterReplayed
	}) {
		t.Fatal("the workflow did not replay its waiting dead letter when it started")
	}
	if got := sinks["snk-out"].count(); got != 1 {
		t.Fatalf("the sink received %d messages, want the 1 replayed", got)
	}
}

// A drain replays the oldest dead letter first. Newest first, an UPDATE and
// the DELETE that followed it for the same row reached the destination in the
// wrong order, and the row the DELETE removed came back.
func TestDrainingReplaysTheOldestDeadLetterFirst(t *testing.T) {
	out := &pipeSink{name: "out"}
	reg, st := drainRegistry(t, out)
	wf := replayWorkflow()
	wf.DeadLetters = true
	older, newer := waiting("dl-older", wf.ID, "fix"), waiting("dl-newer", wf.ID, "fix")
	newer.FailedAt = older.FailedAt.Add(time.Minute)
	_ = st.PutDeadLetter(t.Context(), newer)
	_ = st.PutDeadLetter(t.Context(), older)

	if replayed, _ := reg.ReplayWaitingDeadLetters(t.Context(), wf, "drain"); replayed != 2 {
		t.Fatalf("replayed %d, want 2", replayed)
	}
	got := out.received()
	if len(got) != 2 || !strings.Contains(fmt.Sprint(got[0]["after"]), "dl-older") || !strings.Contains(fmt.Sprint(got[1]["after"]), "dl-newer") {
		t.Fatalf("the sink received %v, want dl-older then dl-newer", got)
	}
}
