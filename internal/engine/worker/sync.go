// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/gsoultan/hermod/internal/factory"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/engine/config"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
)

func (w *Worker) sync(ctx context.Context, initial bool) {
	workerID := w.getWorkerMetricID()
	defer w.trackSyncMetrics(time.Now(), workerID)

	// Optimization: fetch only relevant workflows to reduce storage load and improve scalability.
	// We need:
	// 1. Workflows assigned to us (WorkerID == GUID)
	// 2. Workflows we currently own (OwnerID == GUID)
	// 3. Unassigned active workflows (WorkerID == "" AND Active == true)
	// 4. Workflows that were active but are now inactive (to stop them) - handled by fetching all our assigned ones.

	active := true

	// Fetch assigned workflows (including inactive ones so we can stop them if needed)
	assigned, _, err := w.storage.ListWorkflows(ctx, storage.CommonFilter{WorkerID: w.workerGUID})
	if err != nil {
		w.logger.Error("Worker: failed to list assigned workflows", "error", err)
	}

	// Fetch owned workflows
	owned, _, err := w.storage.ListWorkflows(ctx, storage.CommonFilter{OwnerID: w.workerGUID})
	if err != nil {
		w.logger.Error("Worker: failed to list owned workflows", "error", err)
	}

	// Fetch unassigned active workflows
	unassigned, _, err := w.storage.ListWorkflows(ctx, storage.CommonFilter{WorkerID: "", Active: &active})
	if err != nil {
		w.logger.Error("Worker: failed to list unassigned workflows", "error", err)
	}

	// Combine and deduplicate
	wfMap := make(map[string]storage.Workflow)
	for _, wf := range assigned {
		wfMap[wf.ID] = wf
	}
	for _, wf := range owned {
		wfMap[wf.ID] = wf
	}
	for _, wf := range unassigned {
		wfMap[wf.ID] = wf
	}

	// Also fetch active ones that might have changed their workerID to empty or something else
	// (though unassigned already covers WorkerID=="")
	// For robustness, if total workflows is small, we could just fetch all active.
	// But for large scale, we rely on the above.

	workflows := make([]storage.Workflow, 0, len(wfMap))
	for _, wf := range wfMap {
		workflows = append(workflows, wf)
	}

	srcMap, snkMap := w.loadResourceMaps(ctx)
	// Before any workflow is compared or restarted: a restart builds its
	// connectors from the registry's cache, which has to match storage.
	if w.registry != nil {
		w.registry.ForgetChangedResources(srcMap, snkMap)
	}
	w.updateActiveWorkflowMetrics(workflows, workerID, initial)

	sctx := SyncContext{SourceMap: srcMap, SinkMap: snkMap, WorkerID: workerID}
	w.syncAllWorkflows(ctx, workflows, sctx)

	if initial {
		w.logger.Info("Worker: initial sync complete")
	}
}

func (w *Worker) getWorkerMetricID() string {
	if w.workerGUID != "" {
		return w.workerGUID
	}
	return "default"
}

func (w *Worker) trackSyncMetrics(start time.Time, workerID string) {
	telemetry.WorkerSyncDuration.WithLabelValues(workerID).Observe(time.Since(start).Seconds())
	if r := recover(); r != nil {
		w.logger.Error("Worker: sync panicked", "panic", r)
		telemetry.WorkerSyncErrors.WithLabelValues(workerID).Inc()
	}
}

func (w *Worker) loadResourceMaps(ctx context.Context) (map[string]storage.Source, map[string]storage.Sink) {
	sources, _, _ := w.storage.ListSources(ctx, storage.CommonFilter{})
	sinks, _, _ := w.storage.ListSinks(ctx, storage.CommonFilter{})

	srcMap := make(map[string]storage.Source)
	for _, s := range sources {
		srcMap[s.ID] = s
	}

	snkMap := make(map[string]storage.Sink)
	for _, s := range sinks {
		snkMap[s.ID] = s
	}
	return srcMap, snkMap
}

func (w *Worker) updateActiveWorkflowMetrics(workflows []storage.Workflow, workerID string, initial bool) {
	count := 0
	owned := 0
	for _, wf := range workflows {
		if wf.Active && w.isWorkflowAssigned(wf) {
			count++
			if w.isLeaseOwned(wf) {
				owned++
			}
		}
	}
	telemetry.WorkerActiveWorkflows.WithLabelValues(workerID).Set(float64(count))
	telemetry.WorkerLeasesOwned.WithLabelValues(workerID).Set(float64(owned))
	if initial {
		w.logger.Info("Worker: found active workflows assigned to this worker", "count", count)
	}
}

func (w *Worker) syncAllWorkflows(ctx context.Context, workflows []storage.Workflow, sctx SyncContext) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, 10)
	for i := range workflows {
		wf := workflows[i]
		wg.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					w.logger.Error("Worker: SyncWorkflow panicked", "workflow_id", wf.ID, "panic", r)
				}
			}()
			sem <- struct{}{}
			defer func() { <-sem }()
			w.SyncWorkflow(ctx, wf, sctx)
		})
	}
	wg.Wait()
}

func (w *Worker) SyncWorkflow(ctx context.Context, wf storage.Workflow, sctx SyncContext) {
	if !w.isWorkflowAssigned(wf) {
		w.handleUnassignedWorkflow(ctx, wf)
		return
	}

	if wf.Active && !w.registry.IsEngineRunning(wf.ID) {
		cpu, mem := w.GetMetrics()
		cpuLimit, memLimit := w.admissionLimits()
		if cpu > cpuLimit || mem > memLimit {
			// Shedding load is deliberate, but from the outside it is
			// indistinguishable from a healthy idle platform: the workflow just
			// never starts. Count it so it can be alerted on rather than found
			// by reading logs after someone notices missing data.
			reason := "memory"
			if cpu > cpuLimit {
				reason = "cpu"
			}
			telemetry.WorkerAdmissionRejected.WithLabelValues(sctx.WorkerID, reason).Inc()
			w.logger.Warn("Worker: admission control rejected new workflow",
				"workflow_id", wf.ID, "cpu", cpu, "mem", mem, "reason", reason)
			return
		}
	}

	w.processWorkflowSync(ctx, wf, sctx)
}

func (w *Worker) isWorkflowAssigned(wf storage.Workflow) bool {
	if wf.WorkerID != "" {
		return w.workerGUID != "" && wf.WorkerID == w.workerGUID
	}
	return w.isAssigned(wf.ID, wf.OwnerID)
}

func (w *Worker) isLeaseOwned(wf storage.Workflow) bool {
	return w.workerGUID != "" && wf.OwnerID == w.workerGUID && wf.LeaseUntil != nil && time.Now().Before(*wf.LeaseUntil)
}

func (w *Worker) handleUnassignedWorkflow(ctx context.Context, wf storage.Workflow) {
	if w.registry.IsEngineRunning(wf.ID) {
		w.logger.Info("Worker: workflow handed off, stopping", "workflow_id", wf.ID)
		w.stopWorkflow(ctx, wf.ID)
	}
}

func (w *Worker) processWorkflowSync(ctx context.Context, wf storage.Workflow, sctx SyncContext) {
	isRunning := w.registry.IsEngineRunning(wf.ID)
	if w.workerGUID != "" {
		if !w.ensureLease(ctx, wf, isRunning, sctx.WorkerID) {
			return
		}
	}

	if isRunning {
		w.handleRunningWorkflow(ctx, wf, sctx)
		w.reportWorkflowHealth(ctx, wf.ID)
	} else if wf.Active && wf.Status != "Parked" {
		w.startWorkflow(ctx, wf, sctx.WorkerID)
	}
}

func (w *Worker) ensureLease(ctx context.Context, wf storage.Workflow, isRunning bool, workerID string) bool {
	owned := w.isLeaseOwned(wf)
	if !owned {
		acquired, _ := w.storage.AcquireWorkflowLease(ctx, wf.ID, w.workerGUID, w.leaseTTLSeconds)
		if acquired {
			w.trackLeaseAcquisition(wf, workerID)
			owned = true
		}
	}

	if !owned && isRunning {
		w.logger.Warn("Worker: stopping workflow (lease lost)", "workflow_id", wf.ID)
		w.stopWorkflow(ctx, wf.ID)
		return false
	}
	return owned
}

func (w *Worker) trackLeaseAcquisition(wf storage.Workflow, workerID string) {
	if wf.OwnerID != "" && wf.OwnerID != w.workerGUID {
		telemetry.LeaseStealTotal.WithLabelValues(workerID).Inc()
	} else {
		telemetry.LeaseAcquireTotal.WithLabelValues(workerID).Inc()
	}
}

func (w *Worker) handleRunningWorkflow(ctx context.Context, wf storage.Workflow, sctx SyncContext) {
	if !wf.Active {
		w.logger.Info("Worker: stopping workflow (inactive)", "workflow_id", wf.ID)
		w.restarts.forget(wf.ID)
		_ = w.registry.StopEngine(ctx, wf.ID)
		w.stopLeaseRenewal(wf.ID)
		if w.workerGUID != "" {
			_ = w.storage.ReleaseWorkflowLease(ctx, wf.ID, w.workerGUID)
		}
		return
	}

	if change := w.configChange(wf, sctx); change != "" {
		w.logger.Info("Worker: config changed, restarting", "workflow_id", wf.ID, "changed", change)
		w.noteRestart(ctx, wf.ID, change)
		_ = w.storage.UpdateWorkflowStatus(ctx, wf.ID, "Restarting")
		_ = w.registry.StopEngineWithoutUpdate(ctx, wf.ID)
		w.stopLeaseRenewal(wf.ID)
		w.startWorkflow(ctx, wf, sctx.WorkerID)
		return
	}

	// An answer to a pause, given on a page this worker does not serve, is
	// kept on the workflow's record until the worker running it applies it.
	if w.registry.ApplyHaltDecision(wf) {
		w.logger.Info("Worker: applied an answer to a pause", "workflow_id", wf.ID, "action", wf.Halt.Decision.Action)
	}
}

func (w *Worker) hasConfigChanged(wf storage.Workflow, sctx SyncContext) bool {
	return w.configChange(wf, sctx) != ""
}

// configChange names what differs between the saved workflow and the one
// running here, or returns "" when nothing does. The name goes into the log,
// so a restart nobody asked for says what the worker thought had changed.
func (w *Worker) configChange(wf storage.Workflow, sctx SyncContext) string {
	curWf, ok := w.registry.GetWorkflowConfig(wf.ID)
	if !ok {
		return "not running in this worker"
	}
	if change := workflowChange(curWf, wf); change != "" {
		return change
	}
	return w.resourceConfigChange(wf.ID, sctx.SourceMap, sctx.SinkMap)
}

// workflowChange names the part of the workflow itself that differs.
func workflowChange(cur, next storage.Workflow) string {
	switch {
	case !jsonEqual(cur.Nodes, next.Nodes):
		return "nodes"
	case !jsonEqual(cur.Edges, next.Edges):
		return "edges"
	case workflowRuntimeConfigDiffers(cur, next):
		return "workflow settings"
	}
	return ""
}

// noteRestart counts a config-change restart and, once a workflow is
// restarting too often to be an edit, says so as an ERROR on the workflow's
// own log as well as the process log. Without it a restart loop was one INFO
// line per restart, in the process log only.
func (w *Worker) noteRestart(ctx context.Context, id, change string) {
	count, alarm := w.restarts.note(id, time.Now())
	if !alarm {
		return
	}
	msg := fmt.Sprintf("Workflow restarted %d times in %s because its saved config kept differing from the running one (%s). "+
		"If nobody is editing it, the comparison is wrong and the workflow is being restarted for nothing.",
		count, restartStormWindow, change)
	w.logger.Error("Worker: "+msg, "workflow_id", id, "changed", change)
	if w.storage == nil {
		return
	}
	logCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = w.storage.CreateLog(logCtx, storage.Log{
		Timestamp:  time.Now(),
		Level:      "ERROR",
		Message:    msg,
		WorkflowID: id,
	})
}

// workflowRuntimeConfigDiffers reports whether a saved workflow differs from
// the running one in any field the engine reads at build time.
//
// This used to compare Name, VHost and the dead-letter sink and nothing else, so
// every other engine setting was inert on a running workflow: the reliability
// policy in particular. Ticking "Dry-Run Mode" and saving showed the badge in
// the editor and changed nothing in the engine, which kept writing to the real
// sinks until something unrelated — a node edit, a failover, a stall recovery —
// happened to restart it.
//
// Keep this in step with the overrides the registry applies in
// registry_workflow.go. Anything listed there and missing here is a setting
// that silently does not take effect.
func workflowRuntimeConfigDiffers(cur, next storage.Workflow) bool {
	return cur.Name != next.Name ||
		cur.VHost != next.VHost ||
		cur.DeadLetters != next.DeadLetters ||
		!slices.Equal(cur.DeadLetterKeyFields, next.DeadLetterKeyFields) ||
		cur.PrioritizeDLQ != next.PrioritizeDLQ ||
		cur.DryRun != next.DryRun ||
		cur.DLQThreshold != next.DLQThreshold ||
		cur.MaxRetries != next.MaxRetries ||
		cur.RetryInterval != next.RetryInterval ||
		cur.ReconnectInterval != next.ReconnectInterval ||
		cur.TraceSampleRate != next.TraceSampleRate ||
		cur.OnFailure != next.OnFailure
}

func (w *Worker) startWorkflow(ctx context.Context, wf storage.Workflow, workerID string) {
	w.logger.Info("Worker: starting workflow", "workflow_id", wf.ID)
	err := w.registry.StartWorkflow(wf.ID, wf)
	if err != nil {
		w.logger.Error("Worker: failed to start", "workflow_id", wf.ID, "error", err)
		telemetry.WorkerSyncErrors.WithLabelValues(workerID).Inc()
	} else if w.workerGUID != "" {
		w.startLeaseRenewal(wf.ID)
	}
}

func (w *Worker) reportWorkflowHealth(ctx context.Context, id string) {
	health, ok := w.registry.GetWorkflowHealth(id)
	if !ok {
		return
	}

	// Update storage with real-time stats from the engine
	_ = w.storage.UpdateWorkflowStats(ctx, id, health.Processed, health.Errors, health.Lag)

	// If the workflow is degraded or in error, log the issues for observability
	if health.Status != "healthy" && len(health.Issues) > 0 {
		w.logger.Warn("Worker: workflow health issue detected", "workflow_id", id, "status", health.Status, "issues", health.Issues)
	}
}

func (w *Worker) stopWorkflow(ctx context.Context, id string) {
	w.restarts.forget(id)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				w.logger.Error("Worker: stopWorkflow panicked", "workflow_id", id, "panic", r)
			}
		}()
		// Use context.Background for the actual stop to ensure it completes even if
		// the triggering sync context is canceled, but with a reasonable timeout.
		stopCtx, cancel := context.WithTimeout(context.Background(), config.Shutdown().PerEngine)
		defer cancel()
		_ = w.registry.StopEngineWithoutUpdate(stopCtx, id)
		w.stopLeaseRenewal(id)
		if w.workerGUID != "" {
			_ = w.storage.ReleaseWorkflowLease(context.Background(), id, w.workerGUID)
		}
	}()
}

// resourceConfigChange names the first source or sink whose stored config
// differs from the running one, or returns "".
func (w *Worker) resourceConfigChange(workflowID string, sourceMap map[string]storage.Source, sinkMap map[string]storage.Sink) string {
	if srcConfigs, ok := w.registry.GetSourceConfigs(workflowID); ok {
		if id := changedSourceConfig(srcConfigs, sourceMap); id != "" {
			return "source " + id
		}
	}
	if snkConfigs, ok := w.registry.GetSinkConfigs(workflowID); ok {
		if id := changedSinkConfig(snkConfigs, sinkMap); id != "" {
			return "sink " + id
		}
	}
	return ""
}

// changedSourceConfig returns the id of the first running source whose config
// differs from its stored counterpart, or "".
func changedSourceConfig(running []factory.SourceConfig, stored map[string]storage.Source) string {
	for _, sc := range running {
		dbSrc, exists := stored[sc.ID]
		if !exists {
			continue
		}
		if !jsonEqual(dbSrc.Config, sc.Config) || dbSrc.Type != sc.Type {
			return sc.ID
		}
	}
	return ""
}

// changedSinkConfig returns the id of the first running sink whose config
// differs from its stored counterpart, or "".
func changedSinkConfig(running []factory.SinkConfig, stored map[string]storage.Sink) string {
	for _, sc := range running {
		dbSnk, exists := stored[sc.ID]
		if !exists {
			continue
		}
		if !jsonEqual(dbSnk.Config, sc.Config) || dbSnk.Type != sc.Type {
			return sc.ID
		}
	}
	return ""
}

// jsonEqual reports whether a and b are equal after canonical JSON encoding.
// It is more robust than reflect.DeepEqual for configs that survive a DB/JSON
// round-trip: JSON encoding canonicalizes map key ordering and collapses
// numerically-equal values (e.g. int 1 vs float64 1) that would otherwise make
// reflect.DeepEqual report a spurious change and trigger an endless
// restart loop. It falls back to reflect.DeepEqual if either value cannot be
// marshaled.
func jsonEqual(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	ab, err1 := json.Marshal(a)
	bb, err2 := json.Marshal(b)
	if err1 != nil || err2 != nil {
		return reflect.DeepEqual(a, b)
	}

	var av, bv any
	if err := json.Unmarshal(ab, &av); err != nil {
		return reflect.DeepEqual(a, b)
	}
	if err := json.Unmarshal(bb, &bv); err != nil {
		return reflect.DeepEqual(a, b)
	}

	// Remove internal fields starting with underscore before comparison
	stripInternalFields(av)
	stripInternalFields(bv)

	equal := reflect.DeepEqual(av, bv)
	return equal
}

func stripInternalFields(v any) {
	switch m := v.(type) {
	case map[string]any:
		for k, val := range m {
			if len(k) > 0 && k[0] == '_' {
				delete(m, k)
				continue
			}
			stripInternalFields(val)
		}
	case []any:
		for _, item := range m {
			stripInternalFields(item)
		}
	}
}
