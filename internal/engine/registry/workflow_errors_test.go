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
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/notification"
	"github.com/gsoultan/hermod/internal/storage"
	pkgengine "github.com/gsoultan/hermod/pkg/engine"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
)

// errorBookStorage keeps workflow errors in memory and answers the settings
// and workflow reads an alert makes.
type errorBookStorage struct {
	storage.Storage
	mu       sync.Mutex
	rows     map[string]storage.WorkflowError
	settings string
	workflow storage.Workflow
	fail     bool
}

func (s *errorBookStorage) GetSetting(context.Context, string) (string, error) {
	return s.settings, nil
}
func (s *errorBookStorage) GetWorkflow(context.Context, string) (storage.Workflow, error) {
	return s.workflow, nil
}

func (s *errorBookStorage) AddWorkflowErrors(_ context.Context, errs []storage.WorkflowError) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return errors.New("database unavailable")
	}
	for _, e := range errs {
		s.rows[e.ID] = storage.MergeWorkflowError(s.rows[e.ID], e)
	}
	return nil
}
func (s *errorBookStorage) GetWorkflowError(_ context.Context, id string) (storage.WorkflowError, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.rows[id]
	if !ok {
		return e, storage.ErrNotFound
	}
	return e, nil
}
func (s *errorBookStorage) ListWorkflowErrors(context.Context, storage.WorkflowErrorFilter) ([]storage.WorkflowError, error) {
	return nil, nil
}
func (s *errorBookStorage) FixWorkflowError(context.Context, string, string, time.Time) error {
	return nil
}
func (s *errorBookStorage) PurgeWorkflowErrors(context.Context, time.Time) (int64, error) {
	return 0, nil
}

func (s *errorBookStorage) all() []storage.WorkflowError {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Collect(func(yield func(storage.WorkflowError) bool) {
		for _, e := range s.rows {
			if !yield(e) {
				return
			}
		}
	})
}

var invoiceSync = storage.Workflow{ID: "wf-1", Name: "Invoice sync", VHost: "prod", Nodes: []storage.WorkflowNode{
	{ID: "find-customer", Type: "transformer", Config: map[string]any{"label": "Find customer"}},
	{ID: "erp", Type: "sink", RefID: "snk-erp", Config: map[string]any{"label": "Send to ERP"}},
}}

func newErrorBookRegistry(t *testing.T, settings string) (*Registry, *errorBookStorage, *mockNotificationProvider) {
	t.Helper()
	st := &errorBookStorage{rows: map[string]storage.WorkflowError{}, settings: settings, workflow: invoiceSync}
	r := &Registry{storage: st, logger: telemetry.NewDefaultLogger()}
	p := &mockNotificationProvider{}
	ns := notification.NewService(st)
	ns.AddProvider(p)
	r.notificationService = ns
	return r, st, p
}

func slowLookup() error {
	return &hermod.Diagnosed{Err: errors.New(`lookup "cust-1" timed out after 30012ms`), Diagnosis: &hermod.Diagnosis{
		Kind: "slow_query", Headline: "The lookup's own query was too slow",
		Steps: []hermod.DiagnosisStep{{Kind: "edit_query", Title: "Compare the plain columns", Best: true}},
	}}
}

// Activity › Errors needs one row per problem, counted, with the step and the
// diagnosis the error card lays out. Before this, a failure reached the log
// and the dead letters and was summed nowhere.
func TestFailuresAreGroupedPerStepAndCause(t *testing.T) {
	r, st, _ := newErrorBookRegistry(t, "")
	observe := r.failureObserver(invoiceSync)
	for i := range 212 {
		observe(pkgengine.Failure{NodeID: "find-customer", MessageID: "m-" + string(rune('a'+i%26)), Err: slowLookup(), DeadLettered: true})
	}
	observe(pkgengine.Failure{SinkID: "snk-erp", MessageID: "m-erp", Err: errors.New("401 Unauthorized"), Count: 38})
	r.flushFailures(t.Context(), time.Now())

	rows := st.all()
	if len(rows) != 2 {
		t.Fatalf("want 2 problems, got %d: %+v", len(rows), rows)
	}
	for _, e := range rows {
		switch {
		case e.NodeID == "find-customer":
			if e.Count != 212 || e.Headline != "The lookup's own query was too slow" || !strings.Contains(e.Diagnosis, "slow_query") ||
				!e.DeadLettered || e.VHost != "prod" || e.Kind != storage.WorkflowErrorMessages {
				t.Errorf("lookup problem: %+v", e)
			}
		case e.SinkID == "snk-erp":
			if e.Count != 38 || e.Headline != "401 Unauthorized" || e.DeadLettered {
				t.Errorf("sink problem: %+v", e)
			}
		default:
			t.Errorf("unexpected problem %+v", e)
		}
	}
}

// One alert per problem, not one per message; again only after the window;
// and a follow-up once it has been quiet.
func TestAFailingProblemAlertsOnceThenSaysWhenItRecovers(t *testing.T) {
	r, _, p := newErrorBookRegistry(t, `{"base_url":"https://hermod.example"}`)
	observe := r.failureObserver(invoiceSync)
	t0 := time.Now()

	for range 50 {
		observe(pkgengine.Failure{NodeID: "find-customer", Err: slowLookup(), DeadLettered: true})
	}
	r.flushFailures(t.Context(), t0)
	observe(pkgengine.Failure{NodeID: "find-customer", Err: slowLookup(), DeadLettered: true})
	r.flushFailures(t.Context(), t0.Add(time.Minute))

	titles, msgs := settled(r, p)
	if len(titles) != 1 || titles[0] != "Invoice sync is failing" {
		t.Fatalf("titles %v, want one failing alert", titles)
	}
	for _, want := range []string{"Find customer", "The lookup's own query was too slow", "50 messages", "Dead letters", "Compare the plain columns", "https://hermod.example/activity?tab=errors&error="} {
		if !strings.Contains(msgs[0], want) {
			t.Errorf("alert %q does not say %q", msgs[0], want)
		}
	}

	// Quiet long enough: one recovery, then nothing more.
	r.flushFailures(t.Context(), time.Now().Add(failureQuietFor+time.Minute))
	r.flushFailures(t.Context(), time.Now().Add(2*failureQuietFor))
	titles, msgs = settled(r, p)
	if len(titles) != 2 || titles[1] != "Invoice sync recovered" || !strings.Contains(msgs[1], "Find customer") {
		t.Fatalf("titles %v / %v, want a single recovery after the failing alert", titles, msgs)
	}
}

func TestFailureAlertsCanBeSwitchedOff(t *testing.T) {
	r, st, p := newErrorBookRegistry(t, `{"failure_alerts_off":true}`)
	r.failureObserver(invoiceSync)(pkgengine.Failure{NodeID: "find-customer", Err: slowLookup()})
	r.flushFailures(t.Context(), time.Now())
	if titles, _ := settled(r, p); len(titles) != 0 {
		t.Fatalf("alerts are off, got %v", titles)
	}
	if len(st.all()) != 1 {
		t.Fatal("switching alerts off must not stop the errors page from counting")
	}
}

// A database that is down must not lose the count: what could not be written
// is written by the next flush.
func TestAFailedFlushKeepsTheCount(t *testing.T) {
	r, st, _ := newErrorBookRegistry(t, `{"failure_alerts_off":true}`)
	st.fail = true
	observe := r.failureObserver(invoiceSync)
	for range 3 {
		observe(pkgengine.Failure{NodeID: "find-customer", Err: slowLookup()})
	}
	r.flushFailures(t.Context(), time.Now())
	st.fail = false
	observe(pkgengine.Failure{NodeID: "find-customer", Err: slowLookup()})
	r.flushFailures(t.Context(), time.Now())
	if rows := st.all(); len(rows) != 1 || rows[0].Count != 4 {
		t.Fatalf("got %+v, want one problem counted 4 times", rows)
	}
}

// A workflow that stops on an error is a problem too, so the errors page
// lists it with the ones still running. It already has its own alert
// ("Workflow Error"), so it gets no second one.
func TestAWorkflowThatStopsOnAnErrorIsListed(t *testing.T) {
	r, st, p := newErrorBookRegistry(t, "")
	r.recordWorkflowStopped(t.Context(), "wf-1", "error: source database refused the connection")
	r.flushFailures(t.Context(), time.Now())
	rows := st.all()
	if len(rows) != 1 || rows[0].Kind != storage.WorkflowErrorStopped || !strings.Contains(rows[0].Headline, "refused the connection") {
		t.Fatalf("got %+v", rows)
	}
	if titles, _ := settled(r, p); len(titles) != 0 {
		t.Fatalf("a stopped workflow must not get a second alert here, got %v", titles)
	}
}
