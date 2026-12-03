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
	"fmt"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/engine/registry"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/engine/config"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
)

// Worker syncs the state of workflows from storage to the registry.
type Worker struct {
	storage           WorkerStorage
	registry          *registry.Registry
	logger            hermod.Logger
	interval          time.Duration
	workerID          int
	totalWorkers      int
	workerGUID        string
	workerToken       string
	workerName        string
	workerHost        string
	workerPort        int
	workerDescription string
	lastHealthCheck   time.Time
	leaseTTLSeconds   int

	// admissionCPU and admissionMem override the process-wide load-shedding
	// thresholds for this worker. Zero means use the process-wide value.
	admissionCPU    float64
	admissionMem    float64
	renewMu         sync.Mutex
	renewCancel     map[string]context.CancelFunc
	cacheMu         sync.RWMutex
	workerCache     []storage.Worker
	workerCacheTime time.Time
	workerCacheTTL  time.Duration
	// currentResources is the last reading of the machine this worker runs on.
	//
	// One pointer rather than a float per field: the reading is taken as a unit
	// by checkHealth and read as a unit by selfWorkerEntry, and a set of
	// independent atomics can be observed half-updated — a new core count
	// beside an old memory total, describing a machine that does not exist.
	currentResources atomic.Pointer[storage.WorkerResources]
	draining         atomic.Bool
	healthChecking   atomic.Bool
	shutdownFunc     context.CancelFunc

	// relaySource is what the live status relay reads; nil means the registry.
	relaySource liveStatusSource

	// restarts spots a workflow restarted over and over for a config change.
	restarts restartStorm
}

// NewWorker creates a new worker.
func NewWorker(storage WorkerStorage, registry *registry.Registry) *Worker {
	var logger hermod.Logger = telemetry.NewDefaultLogger()
	if registry != nil {
		if rl := registry.GetLogger(); rl != nil {
			logger = rl
		}
	}
	return &Worker{
		storage:         storage,
		registry:        registry,
		logger:          logger,
		interval:        10 * time.Second,
		workerID:        0,
		totalWorkers:    1,
		workerGUID:      "",
		leaseTTLSeconds: 30,
		renewCancel:     make(map[string]context.CancelFunc),
	}
}

// SetWorkerConfig sets the worker sharding configuration and optional GUID and Token.
func (w *Worker) SetWorkerConfig(workerID, totalWorkers int, workerGUID string, workerToken string) {
	if totalWorkers < 1 {
		totalWorkers = 1
	}
	w.workerID = workerID
	w.totalWorkers = totalWorkers
	w.workerGUID = workerGUID
	w.workerToken = workerToken
	// So a worker-level alert can name which worker it came from. A deployment
	// runs several and "a worker is shutting down" is not actionable without it.
	if w.registry != nil {
		name := workerGUID
		if name == "" {
			name = fmt.Sprintf("worker-%d", workerID)
		}
		w.registry.SetWorkerID(name)
	}
}

// SetStorage updates the worker's storage backend.
func (w *Worker) SetStorage(s storage.Storage) {
	w.storage = s
}

// SetLeaseTTL allows configuring the lease TTL in seconds (default 30).
func (w *Worker) SetLeaseTTL(ttlSeconds int) {
	if ttlSeconds <= 0 {
		ttlSeconds = 30
	}
	w.leaseTTLSeconds = ttlSeconds
}

// SetAdmissionThresholds overrides this worker's load-shedding thresholds. Zero
// or negative leaves the process-wide setting in place.
//
// The process-wide values come from the environment and are read once at
// startup, which is the right shape for an operator setting and the wrong one
// for anything that needs to differ per worker — a worker sized for bursty CDC
// wants different headroom from one polling a few APIs, and a test exercising
// lease failover wants no shedding at all. Passing 1 or above disables that
// dimension, the same escape hatch the environment variables offer.
func (w *Worker) SetAdmissionThresholds(cpu, mem float64) {
	if cpu > 0 {
		w.admissionCPU = cpu
	}
	if mem > 0 {
		w.admissionMem = mem
	}
}

// admissionLimits returns the thresholds this worker admits against.
func (w *Worker) admissionLimits() (cpu, mem float64) {
	cpu, mem = admissionCPUThreshold, admissionMemThreshold
	if w.admissionCPU > 0 {
		cpu = w.admissionCPU
	}
	if w.admissionMem > 0 {
		mem = w.admissionMem
	}
	return cpu, mem
}

// SetSyncInterval sets how often the worker reconciles workflows from storage.
func (w *Worker) SetSyncInterval(d time.Duration) {
	if d < 200*time.Millisecond {
		d = 200 * time.Millisecond
	}
	w.interval = d
}

// SetWorkerCacheTTL sets the TTL for the worker sharding cache.
func (w *Worker) SetWorkerCacheTTL(d time.Duration) {
	w.workerCacheTTL = d
}

// SetRegistrationInfo sets the information used for self-registration.
func (w *Worker) SetRegistrationInfo(name, host string, port int, description string) {
	w.workerName = name
	w.workerHost = host
	w.workerPort = port
	w.workerDescription = description
}

// SetShutdownFunc registers a callback used to stop the host process after the
// worker has gracefully drained. It is typically the application's context
// cancel function so a dedicated worker process exits cleanly.
func (w *Worker) SetShutdownFunc(fn context.CancelFunc) {
	w.shutdownFunc = fn
}

// RequestShutdown asks this worker to begin a graceful shutdown if the given id
// matches its own GUID. It is safe to call concurrently and is a no-op for a
// different identity.
func (w *Worker) RequestShutdown(id string) {
	if id != "" && id == w.workerGUID {
		w.draining.Store(true)
	}
}

// IsDraining reports whether a graceful shutdown has been requested.
func (w *Worker) IsDraining() bool {
	return w.draining.Load()
}

// TriggerShutdown invokes the registered shutdown callback, if any, to stop the
// host process. It is called after the worker has drained.
func (w *Worker) TriggerShutdown() {
	if w.shutdownFunc != nil {
		w.shutdownFunc()
	}
}

// pollShutdownRequest checks whether the platform has flagged this worker for a
// graceful shutdown by reading its own record. It returns true once draining
// should begin.
func (w *Worker) pollShutdownRequest(ctx context.Context) bool {
	if w.draining.Load() {
		return true
	}
	if w.workerGUID == "" {
		return false
	}
	self, err := w.storage.GetWorker(ctx, w.workerGUID)
	if err != nil {
		return false
	}
	if self.Draining {
		w.draining.Store(true)
		return true
	}
	return false
}

// SetResources records a complete reading of the machine.
func (w *Worker) SetResources(res storage.WorkerResources) {
	w.currentResources.Store(&res)
}

// Resources returns the last complete reading, or the zero value if none has
// been taken yet — which reads as "has not said", the same as an old worker.
func (w *Worker) Resources() storage.WorkerResources {
	if res := w.currentResources.Load(); res != nil {
		return *res
	}
	return storage.WorkerResources{}
}

// SetMetrics updates only the two usage fractions, leaving the capacity beside
// them alone.
//
// This is the narrow entry point admission control and its tests use. The
// compare-and-swap loop is what keeps it from clobbering a capacity reading
// taken concurrently by checkHealth: a plain load-modify-store would, and the
// window is exactly the health check that runs on its own goroutine.
func (w *Worker) SetMetrics(cpu, mem float64) {
	for {
		old := w.currentResources.Load()
		next := storage.WorkerResources{}
		if old != nil {
			next = *old
		}
		next.CPUUsage, next.MemoryUsage = cpu, mem
		if w.currentResources.CompareAndSwap(old, &next) {
			return
		}
	}
}

// GetMetrics returns the worker's current resource usage metrics.
func (w *Worker) GetMetrics() (cpu, mem float64) {
	res := w.Resources()
	return res.CPUUsage, res.MemoryUsage
}

// Start starts the worker loop. It is hardened so that an unexpected panic in
// any synchronous step (registration, polling, sync, health checks or cleanup)
// is recovered and surfaced as an error instead of crashing the host process.
// maxConsecutivePanics bounds how many back-to-back panicking sync cycles the
// worker will absorb before it stops and reports failure. One or two are
// treated as transient; beyond that the worker is not making progress and
// should be restarted by its supervisor rather than spinning silently.
const maxConsecutivePanics = 3

func (w *Worker) Start(ctx context.Context) (err error) {
	defer func() {
		if r := recover(); r != nil {
			w.logger.Error("Worker: Start panicked", "panic", r, "stack", string(debug.Stack()))
			err = fmt.Errorf("worker start panicked: %v", r)
		}
	}()
	if w.workerGUID != "" {
		_ = w.SelfRegister(ctx)
	}

	// Ends with this Start, so a restarted worker does not run two relays.
	relayCtx, stopRelay := context.WithCancel(ctx)
	defer stopRelay()
	w.startLiveStatusRelay(relayCtx)

	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	w.logger.Info("Engine worker started.")
	w.checkHealth(ctx)
	w.sync(ctx, true)

	defer w.cleanup(ctx)

	// A single panic in a sync cycle is absorbed so a transient fault does not
	// take the worker down. A persistent one is not: without a limit the loop
	// re-panics every tick forever, flooding logs and making no progress while
	// still looking alive from the outside. After maxConsecutivePanics the
	// worker gives up and surfaces the failure to its supervisor.
	consecutivePanics := 0

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			shouldExit := false
			panicked := false
			var lastPanic any
			func() {
				defer func() {
					if r := recover(); r != nil {
						panicked = true
						lastPanic = r
						w.logger.Error("Worker: sync/health loop panicked", "panic", r, "stack", string(debug.Stack()))
					}
				}()
				if w.pollShutdownRequest(ctx) {
					w.logger.Info("Worker: graceful shutdown requested by platform; draining and handing off workflows")
					shouldExit = true
				} else {
					w.sync(ctx, false)
					w.checkHealth(ctx)
				}
			}()

			if panicked {
				consecutivePanics++
				if consecutivePanics >= maxConsecutivePanics {
					w.logger.Error("Worker: giving up after repeated panics",
						"consecutive_panics", consecutivePanics, "last_panic", lastPanic)
					return fmt.Errorf("worker sync loop panicked %d times consecutively; last panic: %v",
						consecutivePanics, lastPanic)
				}
			} else {
				consecutivePanics = 0
			}

			if shouldExit {
				return nil
			}
		}
	}
}

func (w *Worker) cleanup(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			w.logger.Error("Worker: cleanup panicked", "panic", r, "stack", string(debug.Stack()))
		}
	}()
	// The worker's cleanup is the outermost stage of a graceful stop, so it
	// takes the full budget — which is sized to finish inside the
	// orchestrator's grace period. It was 60s, twice Kubernetes' default, so a
	// rolling deploy SIGKILLed the process while it was still draining.
	cleanupCtx, cancel := context.WithTimeout(context.Background(), config.Shutdown().Total)
	defer cancel()
	if w.registry != nil {
		w.registry.StopAll()
	}
	w.ReleaseAllLeases(cleanupCtx)
	w.Deregister(cleanupCtx)
}

// ReleaseAllLeases releases all workflow leases held by this worker.
func (w *Worker) ReleaseAllLeases(ctx context.Context) {
	if w.workerGUID == "" {
		return
	}
	workflows, _, _ := w.storage.ListWorkflows(ctx, storage.CommonFilter{})

	var wg sync.WaitGroup
	for _, wf := range workflows {
		if wf.OwnerID == w.workerGUID {
			wg.Go(func() {
				_ = w.storage.ReleaseWorkflowLease(ctx, wf.ID, w.workerGUID)
			})
		}
	}
	wg.Wait()
	w.stopAllLeaseRenewals()
}

func (w *Worker) stopAllLeaseRenewals() {
	w.renewMu.Lock()
	defer w.renewMu.Unlock()
	for id, cancel := range w.renewCancel {
		cancel()
		delete(w.renewCancel, id)
	}
}

// Deregister removes the worker entry from storage.
func (w *Worker) Deregister(ctx context.Context) {
	if w.workerGUID != "" {
		_ = w.storage.DeleteWorker(ctx, w.workerGUID)
	}
}

// SelfRegister registers the worker in the storage if it doesn't already exist.
func (w *Worker) SelfRegister(ctx context.Context) error {
	defer func() {
		if r := recover(); r != nil {
			w.logger.Error("Worker: self-registration panicked", "panic", r)
		}
	}()
	if w.workerGUID == "" {
		return nil
	}
	w.cleanupStaleWorkerEntries(ctx)
	_, err := w.storage.GetWorker(ctx, w.workerGUID)
	if err == nil {
		return nil
	}
	name := w.workerName
	if name == "" {
		name = w.workerGUID
	}
	now := time.Now()
	// Take a reading here as well as in checkHealth so the row describes a real
	// machine from the moment it appears. Without it a worker is listed with no
	// cores and no disk until its first health check, which is the window an
	// operator is most likely to be looking at the page.
	//
	// Capacity only, and not published to the local view with SetResources.
	// Both halves of that matter, and both are about the scheduler: see
	// storage.WorkerResources.Capacity for why a load figure persisted here
	// makes every worker grab everything, and note that this reading is taken
	// during process start-up, when CPU is at its spikiest and least
	// representative. The health check loop takes the first load reading that
	// counts, as it did before.
	res := currentHostResources().Capacity()
	return w.storage.CreateWorker(ctx, storage.Worker{
		ID:              w.workerGUID,
		Name:            name,
		Host:            w.workerHost,
		Port:            w.workerPort,
		Description:     w.workerDescription,
		Token:           w.workerToken,
		WorkerResources: res,
		LastSeen:        &now,
	})
}

func (w *Worker) cleanupStaleWorkerEntries(ctx context.Context) {
	workers, _, err := w.storage.ListWorkers(ctx, storage.CommonFilter{})
	if err != nil {
		return
	}
	// Only remove entries that share this worker's identity (a previous
	// registration of the same logical worker) AND are no longer alive. This
	// avoids deleting a distinct, healthy peer that happens to share a name or
	// host:port (e.g. behind NAT or with duplicate configuration).
	staleAfter := w.onlineThreshold()
	for _, wrk := range workers {
		if wrk.ID == w.workerGUID {
			continue
		}
		sameIdentity := (w.workerHost != "" && wrk.Host == w.workerHost && wrk.Port == w.workerPort) ||
			(w.workerName != "" && wrk.Name == w.workerName)
		if sameIdentity && isWorkerStale(wrk, staleAfter) {
			_ = w.storage.DeleteWorker(ctx, wrk.ID)
		}
	}
}

// isWorkerStale reports whether a worker registration has not been seen within
// the given window and is therefore safe to reclaim.
func isWorkerStale(wrk storage.Worker, staleAfter time.Duration) bool {
	if wrk.LastSeen == nil {
		return true
	}
	return time.Since(*wrk.LastSeen) > staleAfter
}

func (w *Worker) startLeaseRenewal(workflowID string) {
	w.renewMu.Lock()
	if _, ok := w.renewCancel[workflowID]; ok {
		w.renewMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.renewCancel[workflowID] = cancel
	interval := time.Duration(max(5, w.leaseTTLSeconds/2)) * time.Second
	w.renewMu.Unlock()

	go w.leaseRenewalLoop(ctx, workflowID, interval)
}

// leaseRenewalOutcome classifies the result of a single lease renewal attempt.
type leaseRenewalOutcome int

const (
	// leaseHeld means the lease is still owned (renewed or re-acquired in place).
	leaseHeld leaseRenewalOutcome = iota
	// leaseTransientError means the renewal could not be confirmed due to a
	// transient failure (e.g. slow storage / API timeout) and should be retried.
	leaseTransientError
	// leaseLost means the lease is genuinely owned by another worker.
	leaseLost
)

// maxLeaseRenewalFailures bounds consecutive transient renewal failures before
// the engine is stopped. A single slow storage call (the log shows
// "context deadline exceeded") must not tear the engine down — and with it the
// CDC source — but persistent failures eventually should so a truly lost lease
// does not stream forever.
const maxLeaseRenewalFailures = 3

func (w *Worker) leaseRenewalLoop(ctx context.Context, workflowID string, interval time.Duration) {
	defer func() {
		if r := recover(); r != nil {
			w.logger.Error("Worker: lease renewal panicked", "workflow_id", workflowID, "panic", r)
		}
	}()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	transientFailures := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			switch w.renewLeaseOnce(ctx, workflowID) {
			case leaseHeld:
				transientFailures = 0
			case leaseTransientError:
				transientFailures++
				if transientFailures < maxLeaseRenewalFailures {
					continue
				}
				w.logger.Warn("Worker: lease renewal failing persistently, stopping workflow", "workflow_id", workflowID, "failures", transientFailures)
				w.stopEngineForLostLease(ctx, workflowID)
				return
			case leaseLost:
				w.logger.Warn("Worker: lease lost to another owner, stopping workflow", "workflow_id", workflowID)
				w.stopEngineForLostLease(ctx, workflowID)
				return
			}
		}
	}
}

// renewLeaseOnce attempts to keep this worker's lease on the workflow. It first
// renews; if renewal updates no row (lease lapsed or changed owner) it tries to
// re-acquire in place before declaring the lease lost. Transient errors are
// distinguished from a genuine loss so a slow storage path does not force a
// teardown.
func (w *Worker) renewLeaseOnce(ctx context.Context, workflowID string) leaseRenewalOutcome {
	renewed, err := w.storage.RenewWorkflowLease(ctx, workflowID, w.workerGUID, w.leaseTTLSeconds)
	if err != nil {
		w.logger.Warn("Worker: lease renewal errored, will retry", "workflow_id", workflowID, "error", err)
		return leaseTransientError
	}
	if renewed {
		return leaseHeld
	}
	acquired, aerr := w.storage.AcquireWorkflowLease(ctx, workflowID, w.workerGUID, w.leaseTTLSeconds)
	if aerr != nil {
		w.logger.Warn("Worker: lease re-acquire errored, will retry", "workflow_id", workflowID, "error", aerr)
		return leaseTransientError
	}
	if acquired {
		w.logger.Info("Worker: lease re-acquired in place", "workflow_id", workflowID)
		return leaseHeld
	}
	return leaseLost
}

// stopEngineForLostLease stops the engine and tears down the renewal loop when
// the lease can no longer be held.
func (w *Worker) stopEngineForLostLease(ctx context.Context, workflowID string) {
	if w.registry != nil {
		_ = w.registry.StopEngineWithoutUpdate(ctx, workflowID)
	}
	w.stopLeaseRenewal(workflowID)
}

func (w *Worker) stopLeaseRenewal(workflowID string) {
	w.renewMu.Lock()
	defer w.renewMu.Unlock()
	if cancel, ok := w.renewCancel[workflowID]; ok {
		cancel()
		delete(w.renewCancel, workflowID)
	}
}
