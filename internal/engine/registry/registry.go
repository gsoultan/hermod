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
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gsoultan/hermod/pkg/infra/sharedcall"
	"golang.org/x/sync/singleflight"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/advisor"
	"github.com/gsoultan/hermod/internal/ai"
	"github.com/gsoultan/hermod/internal/aibudget"
	"github.com/gsoultan/hermod/internal/aiconnection"
	"github.com/gsoultan/hermod/internal/discovery/service"
	"github.com/gsoultan/hermod/internal/engine/registry/interfaces"
	"github.com/gsoultan/hermod/internal/engine/registry/subflow"
	"github.com/gsoultan/hermod/internal/engine/registry/traversal"
	"github.com/gsoultan/hermod/internal/factory"
	"github.com/gsoultan/hermod/internal/governance"
	"github.com/gsoultan/hermod/internal/mesh"
	"github.com/gsoultan/hermod/internal/ml/monitor"
	"github.com/gsoultan/hermod/internal/notification"
	"github.com/gsoultan/hermod/internal/optimizer"
	"github.com/gsoultan/hermod/internal/selfheal"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/sink/failover"
	"github.com/gsoultan/hermod/pkg/comm/source/batchsql"
	sourceform "github.com/gsoultan/hermod/pkg/comm/source/form"
	"github.com/gsoultan/hermod/pkg/comm/transformer"
	pkgengine "github.com/gsoultan/hermod/pkg/engine"
	"github.com/gsoultan/hermod/pkg/engine/config"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
	// Registers the "clickhouse" database/sql driver.
	_ "github.com/gsoultan/hermod/pkg/infra/chdriver"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
	// Registers the "mysql" database/sql driver.
	_ "github.com/gsoultan/hermod/pkg/infra/mysqldriver"
	// Registers caduceus under the "pgx" and "postgres" driver names.
	_ "github.com/gsoultan/hermod/pkg/infra/mssqldriver"
	_ "github.com/gsoultan/hermod/pkg/infra/pgdriver"
	"github.com/gsoultan/hermod/pkg/infra/schema"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
	"github.com/gsoultan/hermod/pkg/ml/worker"
	"github.com/gsoultan/hermod/pkg/security/secrets"
	_ "github.com/sijms/go-ora/v2"
	_ "github.com/snowflakedb/gosnowflake/v2"
	"go.opentelemetry.io/otel"
	_ "modernc.org/sqlite"
)

var tracer = otel.Tracer("hermod-registry")

type SourceFactory func(factory.SourceConfig) (hermod.Source, error)
type SinkFactory func(factory.SinkConfig) (hermod.Sink, error)

type LiveMessage struct {
	WorkflowID string         `json:"workflow_id"`
	NodeID     string         `json:"node_id"`
	Timestamp  time.Time      `json:"timestamp"`
	Data       map[string]any `json:"data"`
	IsError    bool           `json:"is_error"`
	Error      string         `json:"error,omitempty"`
}

type DebuggerEvent struct {
	WorkflowID string         `json:"workflow_id"`
	NodeID     string         `json:"node_id"`
	MsgID      string         `json:"msg_id"`
	Data       map[string]any `json:"data"`
	State      string         `json:"state"` // "paused", "resumed", "aborted"
	// EdgeID names the edge a message is held on by an edge breakpoint; NodeID
	// is then the node it leads to. Empty for a pause before a node.
	EdgeID string `json:"edge_id,omitempty"`
	// PauseID is what a command names to answer this pause. A message held on
	// two edges at once is two pauses, so it is not the message ID alone.
	PauseID string `json:"pause_id,omitempty"`
}

type PIIStats struct {
	Discoveries map[string]uint64 `json:"discoveries"`
	LastUpdated time.Time         `json:"last_updated"`
}

type Registry struct {
	engines map[string]*activeEngine
	mu      sync.RWMutex

	// mlWorker replaces the ML worker in force; tests set it. mlWorkers
	// replaces worker.Default, the provider that answers it.
	mlWorker  *worker.Client
	mlWorkers *worker.Provider
	// mlNow replaces the ML service's clock; tests set it.
	mlNow func() time.Time
	// mlMon watches every prediction this process makes; see mlMonitor.
	mlMon     *monitor.Monitor
	mlMonOnce sync.Once

	// storeMu guards storage and logStorage, and nothing else.
	//
	// These two are swapped while the process runs — by the change-database
	// endpoint and by first-run setup — so every read of them has to be
	// synchronised. They get their own mutex rather than sharing r.mu because
	// several methods read storage while already holding r.mu (StartWorkflow
	// calls ValidateWorkflow under it), and sync.RWMutex is not reentrant:
	// guarding these fields with r.mu would trade a data race for a deadlock.
	//
	// Read them through store() and logStore(); never touch the fields directly
	// outside the accessors and setters below.
	storeMu    sync.RWMutex
	storage    interfaces.RegistryStorage
	logStorage interfaces.RegistryStorage

	config config.Config

	sourceFactory SourceFactory
	sinkFactory   SinkFactory

	evaluator *evaluator.Evaluator

	statusSubs          map[chan telemetry.StatusUpdate]bool
	workflowStatusSubs  map[string]map[chan telemetry.StatusUpdate]bool
	dashboardSubs       map[string]map[chan storage.DashboardStats]bool
	logSubs             map[chan storage.Log]bool
	workflowLogSubs     map[string]map[chan storage.Log]bool
	liveMsgSubs         map[chan LiveMessage]bool
	workflowLiveMsgSubs map[string]map[chan LiveMessage]bool
	debuggerSubs        map[string]map[chan DebuggerEvent]bool
	statusSubsMu        sync.RWMutex
	debuggerSubsMu      sync.RWMutex
	// debuggerSubCount is the number of debugger subscribers across every
	// workflow, written under debuggerSubsMu. The traversal asks about a
	// debugger before every node and edge; at zero it answers without the
	// lock, whose shared reader count otherwise bounces between cores.
	debuggerSubCount atomic.Int32
	debugChans       map[string]chan string
	// debugHeld is the announcement of each pause in debugChans, by the same key.
	debugHeld           map[string]DebuggerEvent
	debugChansMu        sync.Mutex
	lastDashboardUpdate time.Time

	// historyUnsupported latches once a backend reports ErrNotSupported from
	// RecordDashboardSample, so the sampler stops asking. Pebble will never
	// store history; at a five-second tick, retrying costs a failed write and
	// a logged error 17,280 times a day, forever — which would make the
	// backend that stores no history the one that writes the most disk.
	historyUnsupported atomic.Bool

	startTime time.Time

	notificationService *notification.Service
	// replayingDeadLetters holds the ids of dead letters being replayed in
	// this process, so a click and a drain cannot deliver one twice.
	replayingDeadLetters sync.Map
	// drainingDeadLetters holds the ids of workflows whose dead letters are
	// being drained, so a second drain does not race the first.
	drainingDeadLetters sync.Map
	// openDLs knows which records have a dead letter waiting at a sink, so a
	// later delivery of one closes it. See dead_letter_groups.go.
	openDLs openDeadLetters
	// aiBudget is built on first use; see AIBudget.
	aiBudget     *aibudget.Service
	aiBudgetOnce sync.Once

	// aiConnections is built on first use; see AIConnections.
	aiConnections     *aiconnection.Service
	aiConnectionsOnce sync.Once
	// workerID names this worker in worker-level alerts; see SetWorkerID.
	workerID string
	// failures counts every failed message into Activity › Errors; see
	// workflow_errors.go.
	failures failuresState
	// workerShutdownAlerted latches the one-per-process shutdown alert.
	workerShutdownAlerted atomic.Bool
	nodeStates            map[string]any
	nodeStatesMu          sync.Mutex
	lookupCache           map[string]lookupCacheEntry
	lookupCacheMu         sync.RWMutex
	dbPool                map[string]pooledDB
	dbPoolMu              sync.RWMutex
	logger                hermod.Logger
	// supervisor tracks automatic restart attempts for stalled workflows.
	supervisor *supervisorState
	// rebuildWorkflow overrides how a stalled workflow is rebuilt. Nil in
	// production, where restartWorkflowEngine is used.
	rebuildWorkflow func(ctx context.Context, id string, wf storage.Workflow) error
	idleMonitorStop chan struct{}
	stateStore      hermod.StateStore

	// secretMu guards secretManager and expressionSecrets, and nothing else.
	//
	// They are read while a connector is built, and StartWorkflow builds its
	// connectors holding mu. Reading them under mu made every workflow whose
	// source had a config wait on itself. Same split, same reason, as storeMu.
	secretMu      sync.RWMutex
	secretManager secrets.Manager
	// expressionSecrets is the cache secret() and env() read through.
	expressionSecrets *secrets.CachedManager
	schemaRegistry    schema.Registry
	optimizer         *optimizer.Optimizer
	// advisor keeps each running workflow's recent readings for the
	// Tuning tab's recommendations; see registry_advisor.go.
	advisor     *advisor.Advisor
	dqScorer    *governance.Scorer
	meshManager *mesh.Manager

	discoveryService *service.DiscoveryService

	piiStats   map[string]*PIIStats
	piiStatsMu sync.RWMutex

	sourceCache   map[string]storage.Source
	sinkCache     map[string]storage.Sink
	sourceCacheMu sync.RWMutex

	// reconciling tracks suspended messages currently being resumed so overlapping
	// reconciliation ticks on the same worker cannot process the same message twice.
	reconciling   map[string]struct{}
	reconcilingMu sync.Mutex

	sf singleflight.Group
	// calls shares the store reads below between concurrent callers and keeps
	// a read alive until its last waiter leaves; see package sharedcall.
	calls sharedcall.Group

	// backgroundTasks bounds concurrent background work (tracing, PII discovery)
	backgroundTasks chan struct{}

	// Atomic flags for fast-path check of active observers/subscribers
	hasLiveSubs   atomic.Int32
	hasStatusSubs atomic.Int32

	// logWriter persists BroadcastLog lines; logWriteTimeout bounds each
	// write (zero means defaultLogWriteTimeout).
	logWriter       logWriter
	logWriteTimeout time.Duration
	// workflowWatchers counts, per workflow ID, the clients subscribed to that
	// workflow's status — the editor and the detail page. The router reads it
	// once per message to decide whether to take payload samples, so it is an
	// *atomic.Int32 per workflow rather than a lookup under statusSubsMu.
	// Entries are never removed: one small counter per workflow ID ever
	// watched, and a router holding a pointer must keep seeing updates.
	workflowWatchers sync.Map // string -> *atomic.Int32

	// remoteWatched is the set of workflows the platform last said someone has
	// open, on a worker that runs them remotely. Each adds one to its
	// workflow's watcher count; see SetRemotelyWatched.
	remoteWatchedMu sync.Mutex
	remoteWatched   map[string]bool

	ctx    context.Context
	cancel context.CancelFunc
}

type activeEngine struct {
	engine *pkgengine.Engine
	// dbLogger is this workflow's log fan-out, closed when the engine stops so
	// its background flusher does not outlive the run. The supervisor restarts
	// workflows automatically, so a per-start goroutine that is never released
	// accumulates for as long as the worker is up.
	dbLogger   *DatabaseLogger
	cancel     context.CancelFunc
	done       <-chan struct{}
	srcConfigs []factory.SourceConfig
	snkConfigs []factory.SinkConfig
	isWorkflow bool
	// saved is the workflow as stored, before its sub-flows were spliced in;
	// workflow is what the engine runs. The worker compares storage against
	// saved — against workflow, a caller would differ on every sync and be
	// restarted each time.
	saved         storage.Workflow
	workflow      storage.Workflow
	baseProcessed uint64
	baseErrors    uint64
	baseLag       uint64
	startTime     time.Time
	// flushed is what flushStatsToStorage last wrote for this engine, so a
	// tick on which nothing moved writes nothing.
	flushed flushedRows

	// Live components
	sinks []hermod.Sink

	// Workflow maps for resuming
	nodeMap         map[string]*storage.WorkflowNode
	adj             map[string][]string
	nodeIndex       map[string]int
	edgeLabels      map[string][]string
	edgeBreakpoints map[string]bool
	inDegree        map[string]int
	sinkNodeToIndex map[string]int
}

// flushedRows remembers the stats and status rows the five-second flusher last
// stored for one engine.
//
// The flusher used to issue UpdateWorkflowStats and UpdateWorkflowStatus for
// every engine on every tick, whatever the engine had done. An idle deployment
// with N workflows therefore made 2N UPDATEs every five seconds for ever, each
// re-storing the value already in the row: an fsync each on SQLite, a dead
// tuple each on PostgreSQL. Same shape, same fix as statusWriteGate. A write
// that fails is forgotten so the next tick tries again, because remembering a
// value storage refused would leave the row stale for the life of the engine.
type flushedRows struct {
	mu          sync.Mutex
	statsKnown  bool
	processed   uint64
	errors      uint64
	lag         uint64
	statusKnown bool
	status      string
}

// statsChanged reports whether the counters differ from the last ones written,
// recording them when they do.
func (f *flushedRows) statsChanged(processed, errors, lag uint64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.statsKnown && f.processed == processed && f.errors == errors && f.lag == lag {
		return false
	}
	f.statsKnown, f.processed, f.errors, f.lag = true, processed, errors, lag
	return true
}

// statusChanged reports whether status differs from the last one written,
// recording it when it does.
func (f *flushedRows) statusChanged(status string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.statusKnown && f.status == status {
		return false
	}
	f.statusKnown, f.status = true, status
	return true
}

// forgetStats and forgetStatus drop the recorded value after a failed write.
func (f *flushedRows) forgetStats() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statsKnown = false
}

func (f *flushedRows) forgetStatus() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statusKnown = false
}

func (r *Registry) CreateSource(ctx context.Context, cfg factory.SourceConfig) (hermod.Source, error) {
	return r.createSource(ctx, cfg)
}

func (r *Registry) Logger() hermod.Logger {
	return r.logger
}

func (r *Registry) CreateSink(ctx context.Context, cfg factory.SinkConfig) (hermod.Sink, error) {
	return r.createSink(ctx, cfg)
}

func (r *Registry) SetSourceFactory(f SourceFactory) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sourceFactory = f
}

func (r *Registry) SetSinkFactory(f SinkFactory) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sinkFactory = f
}

func (r *Registry) GetSourceFactoryConfig(ctx context.Context, id string) (factory.SourceConfig, error) {
	src, err := r.GetSourceConfig(ctx, id)
	if err != nil {
		return factory.SourceConfig{}, err
	}
	return factory.SourceConfig{
		ID:     src.ID,
		Type:   src.Type,
		VHost:  src.VHost,
		Config: src.Config,
	}, nil
}

func NewRegistry(s storage.Storage, ls ...storage.Storage) *Registry {
	// The channels are registered even when there is no database yet. A first
	// run builds the registry with nil storage and FinalizeInitialSetup attaches
	// the database later with SetStorage, which hands it to the channels that
	// exist; registering them only when storage was given here meant none
	// existed, and a freshly set-up install sent no alert anywhere until it
	// restarted. Until storage arrives the service drops alerts, since there are
	// no settings to read and nowhere to record them.
	ns := notification.NewService(s)
	ns.AddProvider(notification.NewUINotificationProvider(s))
	ns.AddProvider(notification.NewEmailNotificationProvider(s))
	ns.AddProvider(notification.NewTelegramNotificationProvider(s))
	ns.AddProvider(notification.NewSlackNotificationProvider(s))
	ns.AddProvider(notification.NewDiscordNotificationProvider(s))
	ns.AddProvider(notification.NewGenericWebhookProvider(s))
	ns.AddProvider(notification.NewPanmailNotificationProvider(s))
	// Without this a failing channel reported itself to stdout and nowhere
	// else, so a rejected Telegram token looked exactly like no alerts being
	// due.
	ns.SetLogger(telemetry.NewDefaultLogger())

	var logStore storage.Storage
	if len(ls) > 0 {
		logStore = ls[0]
	}
	if logStore == nil {
		logStore = s
	}

	ctx, cancel := context.WithCancel(context.Background())
	reg := &Registry{
		engines:             make(map[string]*activeEngine),
		storage:             s,
		logStorage:          logStore,
		config:              config.DefaultConfig(),
		evaluator:           evaluator.NewEvaluator(),
		statusSubs:          make(map[chan telemetry.StatusUpdate]bool),
		workflowStatusSubs:  make(map[string]map[chan telemetry.StatusUpdate]bool),
		dashboardSubs:       make(map[string]map[chan storage.DashboardStats]bool),
		logSubs:             make(map[chan storage.Log]bool),
		workflowLogSubs:     make(map[string]map[chan storage.Log]bool),
		liveMsgSubs:         make(map[chan LiveMessage]bool),
		workflowLiveMsgSubs: make(map[string]map[chan LiveMessage]bool),
		debuggerSubs:        make(map[string]map[chan DebuggerEvent]bool),
		debugChans:          make(map[string]chan string),
		debugHeld:           make(map[string]DebuggerEvent),
		notificationService: ns,
		nodeStates:          make(map[string]any),
		lookupCache:         make(map[string]lookupCacheEntry),
		supervisor:          newSupervisorState(),
		dbPool:              make(map[string]pooledDB),
		logger:              telemetry.NewDefaultLogger(),
		idleMonitorStop:     make(chan struct{}),
		startTime:           time.Now(),
		secretManager:       &secrets.EnvManager{Prefix: secrets.DefaultEnvPrefix},
		schemaRegistry:      schema.NewStorageRegistry(s),
		dqScorer:            governance.NewScorer(),
		meshManager:         mesh.NewManager(telemetry.NewDefaultLogger()),
		piiStats:            make(map[string]*PIIStats),
		sourceCache:         make(map[string]storage.Source),
		sinkCache:           make(map[string]storage.Sink),
		reconciling:         make(map[string]struct{}),
		sf:                  singleflight.Group{},
		backgroundTasks:     make(chan struct{}, 1000), // Max 1000 concurrent background tasks
		ctx:                 ctx,
		cancel:              cancel,
	}
	reg.discoveryService = service.NewDiscoveryService(reg)
	ns.SetResolver(reg.ResolveGlobalReferences)

	reg.dqScorer.SetNotifier(func(wfID, title, msg string) {
		ctx := context.Background()
		if reg.storage != nil && reg.notificationService != nil {
			wf, err := reg.storage.GetWorkflow(ctx, wfID)
			if err == nil {
				reg.notificationService.Notify(ctx, title, msg, wf)
			}
		}
	})

	assistant := ai.NewSelfHealingService(reg.logger)
	assistant.SetProviderCheck(reg.CheckAIProvider)
	reg.optimizer = optimizer.NewOptimizer(reg.logger, optimizer.NewAIOptimizer(assistant, reg.logger), func(wfID, title, msg string) {
		ctx := context.Background()
		if reg.storage != nil && reg.notificationService != nil {
			wf, err := reg.storage.GetWorkflow(ctx, wfID)
			if err == nil {
				reg.notificationService.Notify(ctx, title, msg, wf)
			}
		}
	})

	// Start background maintenance routines
	go reg.runIdleMonitor()
	go reg.runFailureBook()
	go reg.runRetentionPurge()
	go reg.startReconciliationLoop(ctx)
	go reg.optimizer.Start(reg.ctx)
	reg.advisor = advisor.New(advisor.DefaultCapacity)
	go reg.runAdvisorSampler(advisor.SampleInterval)
	go reg.runStatusFlusher()
	go reg.runWatchedStatusPusher(watchedStatusInterval)
	go reg.runDashboardSampler(dashboardSampleInterval())
	reg.publishExpressionSecrets()
	return reg
}

func (r *Registry) Close() {
	r.cancel()
	r.stopLogWriters(defaultLogWriteTimeout)

	r.dbPoolMu.Lock()
	defer r.dbPoolMu.Unlock()
	for _, entry := range r.dbPool {
		r.logger.Info("Closing database connection pool", "source_id", entry.sourceID)
		closeSQLPool(entry.db)
	}
	r.dbPool = make(map[string]pooledDB)
}

func (r *Registry) runStatusFlusher() {
	defer func() {
		if p := recover(); p != nil {
			r.logger.Error("Registry: status flusher panicked", "panic", p)
		}
	}()
	// Flush every 5 seconds
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.ctx.Done():
			return
		case <-ticker.C:
			r.flushStatsToStorage()
		}
	}
}

func (r *Registry) flushStatsToStorage() {
	// Read the field through the accessor, which holds the lock.
	//
	// This runs on a ticker, so it is concurrent with any request that swaps
	// storage — changing the database from Settings, or completing first-run
	// setup. Reading r.storage directly here was a data race against
	// SetStorage, and taking the value once also means the whole flush uses one
	// consistent store rather than possibly straddling a swap.
	store := r.GetStorage()
	if store == nil {
		return
	}

	r.mu.Lock()
	engines := make([]*activeEngine, 0, len(r.engines))
	for _, ae := range r.engines {
		engines = append(engines, ae)
	}
	r.mu.Unlock()

	for _, ae := range engines {
		status := ae.engine.GetStatus()
		processed := ae.baseProcessed + status.ProcessedCount
		errors := ae.baseErrors + status.DeadLetterCount
		lag := engineLag(status)

		// Only rows that moved. See flushedRows for what unconditional writes
		// cost an idle deployment.
		if ae.flushed.statsChanged(processed, errors, lag) {
			if err := store.UpdateWorkflowStats(r.ctx, ae.workflow.ID, processed, errors, lag); err != nil {
				ae.flushed.forgetStats()
			}
		}

		// The status-change callback writes status as it happens; this keeps
		// the row in sync should that write have been refused.
		if ae.flushed.statusChanged(status.EngineStatus) {
			if err := store.UpdateWorkflowStatus(r.ctx, ae.workflow.ID, status.EngineStatus); err != nil {
				ae.flushed.forgetStatus()
			}
		}
	}
}

func (r *Registry) runRetentionPurge() {
	defer func() {
		if p := recover(); p != nil {
			r.logger.Error("Registry: retention purge panicked", "panic", p)
		}
	}()
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()

	// Run once on startup
	r.purgeRetention()

	for {
		select {
		case <-r.ctx.Done():
			return
		case <-ticker.C:
			r.purgeRetention()
		}
	}
}

func (r *Registry) purgeRetention() {
	// Hourly ticker, so concurrent with any storage swap — see
	// flushStatsToStorage. Both fields are read once, through their locking
	// accessors.
	store := r.GetStorage()
	if store == nil {
		return
	}
	logStore := r.GetLogStorage()

	ctx := context.Background()

	// Dashboard history is append-only on a five-second tick, so it is the one
	// table here that grows without anyone doing anything. A retention of zero
	// means "keep none", and the same expression sweeps the table clean —
	// including rows written before somebody turned history off.
	//
	// A backend that does not store history has nothing to purge, so its
	// ErrNotSupported is not an operator-visible failure; logging it hourly
	// would be noise that never changes.
	if err := store.PurgeDashboardHistory(ctx, time.Now().Add(-dashboardHistoryRetention())); err != nil &&
		!errors.Is(err, hermod.ErrNotSupported) {
		r.logger.Error("Registry: purging dashboard history failed", "error", err)
	}

	r.purgeMLPredictionLogs(ctx, store, logStore)
	r.purgeDeadLetters(ctx, store)
	r.purgeFormSubmissions(ctx, store)

	// Taken before the read: a workflow created after this moment may be
	// missing from the list, so its traces must not be swept as an orphan's.
	listedAt := time.Now()
	workflows, total, err := store.ListWorkflows(ctx, storage.CommonFilter{Limit: workflowPageForRetention})
	if err != nil {
		return
	}

	r.purgeVHostHistory(ctx, store, logStore, workflows)

	// One sweep of the trace tables, built from every workflow's own window,
	// rather than one full-table delete per workflow per hour driven by
	// whichever cutoff the loop happened to be holding.
	traces := storage.TraceRetention{
		Keep: make(map[string]time.Time, len(workflows)),
		Live: make(map[string]struct{}, len(workflows)),
		// Only as much as this page. A deployment with more workflows than one
		// page must not have everything past the first page mistaken for
		// deleted workflows and swept.
		LiveIsComplete: len(workflows) == total,
		ListedAt:       listedAt,
	}
	if !traces.LiveIsComplete {
		r.logger.Warn("Registry: more workflows than one retention page, so traces of "+
			"deleted workflows are not reclaimed this sweep",
			"listed", len(workflows), "total", total)
	}

	// audit_logs is one table for the whole deployment, so it gets one sweep at
	// the most conservative window any workflow asks for. It used to be swept
	// once per workflow at that workflow's own window: N full-range deletes an
	// hour, and the shortest window among them deciding what every workflow's
	// audit trail kept.
	var auditCutoff time.Time

	logDays := globalLogRetentionDays(ctx, store)

	for _, wf := range workflows {
		traces.Live[wf.ID] = struct{}{}
		// parseDuration, not time.ParseDuration: these windows are written by
		// the workflow editor, which defaults the field to "7d", and Go's
		// parser has no "d" unit. Using it here meant the parse failed on the
		// default value and — because the call site only acted when err was
		// nil — the sweep was skipped silently, on every workflow, forever.
		// message_trace_steps stores before_data and after_data, so that is
		// the whole payload twice per node per message with nothing deleting
		// it. Found on a deployment whose PostgreSQL grew 50 GB in hours.
		//
		// A failed parse is now logged rather than swallowed. The window is
		// operator-supplied and there is no safe fallback — defaulting to a
		// short one would delete traces nobody asked to lose, and defaulting
		// to none restores exactly this bug — so the only honest move is to
		// keep the data and say why.
		//
		// A workflow whose window is unset, zero or unparseable gets no entry
		// in Keep and therefore keeps everything, which is what it did before.
		if wf.TraceRetention != "" && wf.TraceRetention != "0" {
			if duration, err := parseDuration(wf.TraceRetention); err != nil {
				r.logger.Error("Registry: trace retention is not a duration, so traces "+
					"are never purged and message_trace_steps grows without bound",
					"workflow_id", wf.ID, "trace_retention", wf.TraceRetention, "error", err)
			} else {
				traces.Keep[wf.ID] = time.Now().Add(-duration)
			}
		}

		if wf.AuditRetention != "" && wf.AuditRetention != "0" {
			if duration, err := parseDuration(wf.AuditRetention); err != nil {
				r.logger.Error("Registry: audit retention is not a duration, so audit "+
					"logs are never purged",
					"workflow_id", wf.ID, "audit_retention", wf.AuditRetention, "error", err)
			} else if cutoff := time.Now().Add(-duration); auditCutoff.IsZero() || cutoff.Before(auditCutoff) {
				auditCutoff = cutoff
			}
		}

		// Purge Workflow Logs: the workflow's own window, else the global one.
		retentionDays := logDays
		if wf.RetentionDays != nil {
			retentionDays = *wf.RetentionDays
		}
		if retentionDays > 0 {
			before := time.Now().AddDate(0, 0, -retentionDays)
			if logStore != nil {
				_ = logStore.DeleteLogs(ctx, storage.LogFilter{
					Until:      before,
					WorkflowID: wf.ID,
				})
			}
		}
	}

	if logStore != nil && !auditCutoff.IsZero() {
		if err := logStore.PurgeAuditLogs(ctx, auditCutoff); err != nil {
			r.logger.Error("Registry: purging audit logs failed", "error", err)
		}
	}

	// One sweep, after the whole policy is known. Trace retention is the only
	// one of these that cannot be applied a workflow at a time: the delete has
	// to carry a workflow predicate, and on PostgreSQL a day partition holds
	// every workflow's rows at once, so what may be dropped depends on the most
	// conservative window in the deployment rather than on this iteration's.
	if logStore != nil {
		if err := logStore.PurgeMessageTraces(ctx, traces); err != nil {
			r.logger.Error("Registry: purging message traces failed", "error", err)
		}
	}

	// Global purge for logs without workflow (system logs)
	if logStore != nil && logDays > 0 {
		_ = logStore.DeleteLogs(ctx, storage.LogFilter{
			Until:           time.Now().AddDate(0, 0, -logDays),
			WithoutWorkflow: true,
		})
	}
}

// workflowPageForRetention is how many workflows one sweep reads.
//
// It also decides whether the sweep may reclaim the traces of deleted
// workflows: that needs the complete set, and this is how the sweep knows
// whether it has one.
const workflowPageForRetention = 1000

// DeleteWorkflowTraces removes the traces of a workflow that has been deleted.
//
// Here rather than in storage.DeleteWorkflow because traces live in the log
// store, and SetLogStorage may point that at a different database from the one
// holding workflows — a cascade inside the workflow store would delete from the
// wrong place and silently leave the real rows behind. The Registry is the
// object that knows both.
//
// Best effort by design: the hourly sweep reclaims anything this misses, so a
// failure here costs space until the next tick rather than failing the delete
// the operator actually asked for.
func (r *Registry) DeleteWorkflowTraces(ctx context.Context, workflowID string) {
	store := r.GetLogStorage()
	if store == nil {
		store = r.GetStorage()
	}
	if store == nil {
		return
	}
	if err := store.DeleteWorkflowMessageTraces(ctx, workflowID); err != nil {
		r.logger.Error("Registry: could not delete the traces of a deleted workflow; "+
			"the hourly retention sweep will reclaim them",
			"workflow_id", workflowID, "error", err)
	}
}

// ForgetWorkflow is what the delete handlers call once a workflow's row is
// gone: its traces are removed from the log store and every in-process record
// keyed by its ID is dropped.
//
// piiStats, the supervisor's restart history and the node-state cache are all
// per workflow and nothing removed an entry when the workflow was deleted. Each
// is small, but a deployment that creates and deletes workflows -- every CI
// run does -- grew them for the life of the process.
func (r *Registry) ForgetWorkflow(ctx context.Context, workflowID string) {
	r.DeleteWorkflowTraces(ctx, workflowID)

	r.piiStatsMu.Lock()
	delete(r.piiStats, workflowID)
	r.piiStatsMu.Unlock()

	if r.supervisor != nil {
		r.supervisor.clearStallHistory(workflowID)
	}

	prefix := workflowID + ":"
	r.nodeStatesMu.Lock()
	for key := range r.nodeStates {
		if strings.HasPrefix(key, prefix) {
			delete(r.nodeStates, key)
		}
	}
	r.nodeStatesMu.Unlock()
}

// CloseSourcePools closes and drops every connection pool opened for a source.
//
// The delete handler calls it once the source's row is gone. GetOrOpenDB keeps
// one *sql.DB per source and deleting the source removed the row and nothing
// else: the pool, its idle connections and database/sql's opener goroutine
// stayed until the process exited.
func (r *Registry) CloseSourcePools(sourceID string) {
	r.dbPoolMu.Lock()
	defer r.dbPoolMu.Unlock()
	for key, entry := range r.dbPool {
		if entry.sourceID != sourceID {
			continue
		}
		r.logger.Info("Closing database connection pool of a deleted source", "source_id", sourceID)
		closeSQLPool(entry.db)
		delete(r.dbPool, key)
	}
}

func (r *Registry) runIdleMonitor() {
	defer func() {
		if p := recover(); p != nil {
			r.logger.Error("Registry: idle monitor panicked", "panic", p)
		}
	}()
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-r.ctx.Done():
			return
		case <-ticker.C:
			r.checkIdleWorkflows()
		}
	}
}

func (r *Registry) checkIdleWorkflows() {
	r.mu.Lock()
	engines := make(map[string]*activeEngine)
	maps.Copy(engines, r.engines)
	r.mu.Unlock()

	for id, ae := range engines {
		if !ae.isWorkflow || ae.workflow.IdleTimeout == "" || ae.workflow.Tier == storage.WorkflowTierHot {
			continue
		}

		timeout, err := parseDuration(ae.workflow.IdleTimeout)
		if err != nil || timeout <= 0 {
			continue
		}

		lastActivity := ae.engine.LastMsgTime()
		if lastActivity.IsZero() {
			// If it never had a message, check when it was started (if we tracked it)
			// For now, let's just skip it to be safe, or we could track start time in activeEngine.
			continue
		}

		if time.Since(lastActivity) > timeout {
			r.logger.Info("Workflow idle timeout exceeded, parking...",
				"workflow_id", id,
				"idle_duration", time.Since(lastActivity).String(),
				"timeout", ae.workflow.IdleTimeout,
			)

			// Park the workflow
			go func(wfID string) {
				ctx := context.Background() // Background since it's an async parking task
				// 1. Stop the engine locally
				_ = r.stopEngine(ctx, wfID, false)

				// 2. Update status to "Parked" in storage
				s := r.GetStorage()
				if s != nil {
					if workflow, err := s.GetWorkflow(ctx, wfID); err == nil {
						// Keep Active=true so it stays assigned, but Status=Parked to prevent auto-restart
						workflow.Status = "Parked"
						_ = s.UpdateWorkflow(ctx, workflow)
					}
				}
			}(id)
		}
	}
}

func (r *Registry) GetLogger() hermod.Logger {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.logger
}

func (r *Registry) GetMeshManager() *mesh.Manager {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.meshManager
}

// store returns the current primary storage. Use it for every read; the field
// is swapped at runtime. See the storeMu comment on the struct.
func (r *Registry) store() interfaces.RegistryStorage {
	r.storeMu.RLock()
	defer r.storeMu.RUnlock()
	return r.storage
}

// logStore returns the current log storage, on the same terms as store().
func (r *Registry) logStore() interfaces.RegistryStorage {
	r.storeMu.RLock()
	defer r.storeMu.RUnlock()
	return r.logStorage
}

func (r *Registry) GetStorage() storage.Storage {
	if s, ok := r.store().(storage.Storage); ok {
		return s
	}
	return nil
}

func (r *Registry) GetLogStorage() storage.Storage {
	if s, ok := r.logStore().(storage.Storage); ok {
		return s
	}
	return nil
}

func (r *Registry) SetLogger(logger hermod.Logger) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.logger = logger
}

func (r *Registry) SetStorage(s storage.Storage) {
	r.storeMu.Lock()
	r.storage = s
	r.storeMu.Unlock()

	// notificationService and schemaRegistry live under r.mu, so they are
	// updated separately — holding both mutexes at once is what the split is
	// there to avoid.
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.notificationService != nil {
		r.notificationService.SetStorage(s)
	}
	if r.optimizer != nil && s != nil {
		r.wireSelfHealing(s)
	}
	if r.schemaRegistry != nil {
		if sr, ok := r.schemaRegistry.(*schema.StorageRegistry); ok {
			sr.SetStorage(s)
		}
	}
}

// wireSelfHealing points the optimizer's self-correction gate at s: fixes
// become stored proposals that only an approval applies, and AI mapping
// suggestions are on only when the environment configures a connection.
// The caller holds r.mu.
func (r *Registry) wireSelfHealing(s storage.Storage) {
	r.optimizer.SetProposer(selfheal.NewService(s, nil))
	adv, err := selfheal.AdvisorFromEnv(os.Getenv, s)
	if err != nil {
		r.logger.Error("Self-healing AI mapping suggestions are off", "error", err)
		return
	}
	if adv != nil {
		r.optimizer.SetMappingAdvisor(adv)
	}
}

func (r *Registry) SetLogStorage(s storage.Storage) {
	r.storeMu.Lock()
	r.logStorage = s
	r.storeMu.Unlock()

	r.mu.Lock()
	defer r.mu.Unlock()
	if dl, ok := r.logger.(*DatabaseLogger); ok {
		dl.UpdateStorage(s)
	}
}

func (r *Registry) SetSecretManager(mgr secrets.Manager) {
	r.secretMu.Lock()
	r.secretManager = mgr
	r.secretMu.Unlock()
	r.publishExpressionSecrets()
}

// vhostSecrets answers a secret for a vhost: from the secrets that vhost holds
// in storage, then from the global manager. Storage and the manager are read
// each time, because both can be replaced while the registry runs.
func (r *Registry) vhostSecrets() *secrets.VHostManager {
	r.secretMu.RLock()
	global := r.secretManager
	r.secretMu.RUnlock()
	return &secrets.VHostManager{Store: registryVHostStore{r}, Global: global}
}

// ResolveGlobalReferences expands the secret and env references in a global
// setting -- one no vhost owns, such as the notification channels -- from the
// global secret manager and the HERMOD_ENV_ variables. No vhost's secrets are
// read: a vhost could otherwise shadow a name the settings use and choose
// where an administrator's credential is sent.
func (r *Registry) ResolveGlobalReferences(ctx context.Context, value string) (string, error) {
	return secrets.ExpandReferences(ctx, r.vhostSecrets(), "", value)
}

// registryVHostStore reads a vhost's secret out of whatever storage the
// registry currently has. A backend with no vhost secrets holds none.
type registryVHostStore struct{ r *Registry }

func (s registryVHostStore) VHostSecret(ctx context.Context, vhost, name string) (string, bool, error) {
	store, ok := s.r.store().(storage.VHostSecretStore)
	if !ok {
		return "", false, nil
	}
	secret, err := store.GetVHostSecret(ctx, vhost, name)
	if errors.Is(err, storage.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return secret.Value, true, nil
}

// expressionSecretSource is what secret() and env() read: the registry's
// vhost-then-global lookup, asked afresh on a cache miss.
type expressionSecretSource struct{ r *Registry }

func (s expressionSecretSource) Get(ctx context.Context, key string) (string, error) {
	return s.r.vhostSecrets().Get(ctx, key)
}

func (s expressionSecretSource) GetScoped(ctx context.Context, vhost, key string) (string, error) {
	return s.r.vhostSecrets().GetScoped(ctx, vhost, key)
}

// InvalidateVHostSecret forgets what expressions cached for one vhost's
// secret. The API calls it after a secret is saved or deleted, so the next
// message reads the new value instead of waiting out the cache.
func (r *Registry) InvalidateVHostSecret(vhost, name string) {
	r.secretMu.RLock()
	cache := r.expressionSecrets
	r.secretMu.RUnlock()
	if cache != nil {
		cache.Invalidate(vhost, name)
	}
}

// How long, how many and how patiently the expression functions secret() and
// env() remember what the secret manager answered.
const (
	expressionSecretTTL     = time.Minute
	expressionSecretMaxKeys = 256
	expressionSecretTimeout = 2 * time.Second
)

// publishExpressionSecrets points secret() and env() at this registry's
// secrets, through a cache: an expression reads its secrets once per message,
// and both storage and Vault or AWS are a round trip. The cache is keyed by
// vhost and name. Connector configs read the lookup directly -- they resolve
// once, when the connector is built.
func (r *Registry) publishExpressionSecrets() {
	cache := secrets.NewCachedManager(expressionSecretSource{r}, expressionSecretTTL, expressionSecretMaxKeys, expressionSecretTimeout)
	r.secretMu.Lock()
	r.expressionSecrets = cache
	r.secretMu.Unlock()
	evaluator.SetSecretSource(cache)
}

func (r *Registry) SetStateStore(ss hermod.StateStore) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stateStore = ss
}

func getConfigString(config map[string]any, key string) string {
	if val, ok := config[key]; ok {
		if s, ok := val.(string); ok {
			return s
		}
		return fmt.Sprintf("%v", val)
	}
	return ""
}

// dbPoolKey identifies a pooled connection by both the source it belongs to and
// the connection details it was opened with.
//
// The ID alone is not enough. The discovery paths — the SQL query builder, table
// sampling, schema discovery — reach GetOrOpenDB through GetDB, which supplies an
// ad-hoc config and no ID at all, so every one of those calls collides on the
// empty key and is served whichever database happened to be opened first. The
// user sees their query fail with "relation ... does not exist" for a table that
// does exist, because it ran against a different database than the one they
// picked. Folding the config in also means editing a stored source's host,
// database or credentials reopens the pool instead of handing back a connection
// to the old server for as long as it still pings.
//
// The vhost is folded in as well: a {{secret.NAME}} in the config resolves in
// the source's vhost, so the same config text names a different database in a
// different vhost.
func dbPoolKey(src storage.Source) string {
	h := sha256.New()
	// Length-prefix every field: without it a separator shifted into a value
	// would let two different configs hash to the same digest.
	write := func(s string) {
		h.Write([]byte(strconv.Itoa(len(s))))
		h.Write([]byte{':'})
		h.Write([]byte(s))
	}
	write(src.Type)
	write(src.VHost)
	for _, k := range slices.Sorted(maps.Keys(src.Config)) {
		write(k)
		write(src.Config[k])
	}
	return src.ID + "|" + hex.EncodeToString(h.Sum(nil))
}

// pingCtx is the context used for pool liveness checks. It falls back to a
// background context because a Registry built as a zero value (as several tests
// do) has no lifecycle context, and a nil one panics inside PingContext.
func (r *Registry) pingCtx() context.Context {
	if r.ctx == nil {
		return context.Background()
	}
	return r.ctx
}

// poolPingTimeout bounds the liveness check GetOrOpenDB runs on a cached pool.
//
// It used to have no bound at all. A pooled connection whose peer had gone
// without closing it made the ping wait on a reply that never came, and every
// message that asked for the pool waited with it -- before its statement was
// sent, so the database showed nothing running and nothing locked. A variable
// so tests can shorten it.
var poolPingTimeout = 5 * time.Second

// pgConnectTimeout is the dial limit for a Postgres pool whose DSN sets no
// connect_timeout of its own.
const pgConnectTimeout = 15 * time.Second

// pingPool runs one bounded liveness check on db, under ctx.
func pingPool(ctx context.Context, db *sql.DB) error {
	ctx, cancel := context.WithTimeout(ctx, poolPingTimeout)
	defer cancel()
	return db.PingContext(ctx)
}

// pingTimedOut reports whether a ping failed only because it ran out of time.
// That says the pool was busy or one of its connections was dead -- the ping
// discards a dead one -- not that the pool itself is wrong, so it is no reason
// to close a pool other messages have statements running on.
func pingTimedOut(err error) bool {
	return errors.Is(err, context.DeadlineExceeded)
}

func (r *Registry) GetOrOpenDB(src storage.Source) (*sql.DB, error) {
	return r.getOrOpenDB(r.pingCtx(), src)
}

// cachedPool is the pool cached under poolKey if a bounded ping says it can be
// used, nil with no error when it has to be opened again, and an error when the
// caller's context ended first.
func (r *Registry) cachedPool(ctx context.Context, poolKey string) (*sql.DB, error) {
	r.dbPoolMu.RLock()
	entry, ok := r.dbPool[poolKey]
	r.dbPoolMu.RUnlock()
	if !ok {
		return nil, nil
	}

	if entry.recentlyChecked() {
		return entry.db, nil
	}

	// Ping outside the lock to avoid blocking other sources during network I/O
	err := pingPool(ctx, entry.db)
	if err == nil {
		entry.markChecked()
		return entry.db, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, fmt.Errorf("checking the database connection: %w", ctxErr)
	}
	if pingTimedOut(err) {
		// Busy, not wrong: pinging it again on the next message would only
		// queue that message behind the same connections.
		entry.markChecked()
		return entry.db, nil
	}
	return nil, nil
}

// getOrOpenDB is GetOrOpenDB for a caller with its own context: the liveness
// check stops when that context ends, so a step timeout or a workflow stop
// reaches a message that is waiting for its pool.
func (r *Registry) getOrOpenDB(ctx context.Context, src storage.Source) (*sql.DB, error) {
	poolKey := dbPoolKey(src)

	// 1. Fast path: the cached pool, when it answers.
	if db, err := r.cachedPool(ctx, poolKey); db != nil || err != nil {
		return db, err
	}

	// 2. Slow path: open or reopen the pool using singleflight to prevent
	// redundant connection attempts (thundering herd) during heavy startup.
	val, err, _ := r.sf.Do("db:"+poolKey, func() (any, error) {
		// Re-check existing pool under RLock after acquiring singleflight
		r.dbPoolMu.RLock()
		entry, ok := r.dbPool[poolKey]
		r.dbPoolMu.RUnlock()

		if ok {
			// On the registry's context, not a caller's: every caller waiting
			// on this singleflight shares the answer.
			err := pingPool(r.pingCtx(), entry.db)
			if err == nil || pingTimedOut(err) {
				return entry.db, nil
			}
			// Ping failed: close the stale pool and prepare to reopen
			closeSQLPool(entry.db)
		}

		return r.openPool(src, poolKey)
	})

	if err != nil {
		return nil, err
	}
	db, _ := val.(*sql.DB)
	return db, nil
}

// SourceConnString is the connection string GetOrOpenDB opens for src, with
// its secret references resolved, and the database/sql driver it uses. A
// batch_sql source answers for the database it reads. The string carries the
// password: it must never be logged or put in an error.
func (r *Registry) SourceConnString(ctx context.Context, src storage.Source) (connStr, driverName string, err error) {
	sourceType, config, vhost := src.Type, src.Config, src.VHost
	if sourceType == "batch_sql" {
		// Resolve the underlying database source
		underlyingID := config["source_id"]
		if underlying, err := r.GetSourceConfig(ctx, underlyingID); err == nil {
			sourceType = underlying.Type
			config = underlying.Config
			// Its references are its own vhost's to answer.
			vhost = underlying.VHost
		}
	}
	resolvedConfig, err := r.resolveSecrets(ctx, vhost, config)
	if err != nil {
		return "", "", err
	}
	// Resolve the actual database/sql driver name from the user-facing type using
	// the single source of truth shared with placeholder generation.
	driverName, ok := sqlutil.CanonicalDriver(sourceType)
	if !ok {
		return "", "", fmt.Errorf("unsupported source type for generic sql: %s", sourceType)
	}
	return factory.BuildConnectionString(resolvedConfig, sourceType), driverName, nil
}

// SourceLocation is SourceConnString for any source whose change log can be
// watched: MongoDB's too, which no database/sql driver reads and which is
// named "mongodb".
func (r *Registry) SourceLocation(ctx context.Context, src storage.Source) (connStr, driverName string, err error) {
	if src.Type != "mongodb" {
		return r.SourceConnString(ctx, src)
	}
	cfg, err := r.resolveSecrets(ctx, src.VHost, src.Config)
	if err != nil {
		return "", "", err
	}
	return factory.MongoURI(cfg), "mongodb", nil
}

// openPool opens a new pool for src, caches it under poolKey and closes the
// pools the source held under connection details it no longer has.
func (r *Registry) openPool(src storage.Source, poolKey string) (*sql.DB, error) {
	connStr, driverName, err := r.SourceConnString(context.Background(), src)
	if err != nil {
		return nil, err
	}

	var newDB *sql.DB
	if driverName == "pgx" {
		newDB, err = openPostgresPool(r.pingCtx(), connStr)
	} else {
		newDB, err = openSQLDB(driverName, connStr)
	}
	if err != nil {
		return nil, err
	}

	r.dbPoolMu.Lock()
	// A source holds at most one pool. Pools opened for its previous
	// connection details can never be asked for again, so close them here
	// instead of letting an edited source leak one pool per edit.
	for key, stale := range r.dbPool {
		if key != poolKey && stale.sourceID == src.ID {
			closeSQLPool(stale.db)
			delete(r.dbPool, key)
		}
	}
	bindSQLPool(newDB, driverName, connStr)
	r.dbPool[poolKey] = newPooledDB(src.ID, newDB)
	r.dbPoolMu.Unlock()

	return newDB, nil
}

func (r *Registry) SetFactories(sourceFactory SourceFactory, sinkFactory SinkFactory) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sourceFactory = sourceFactory
	r.sinkFactory = sinkFactory
}

// resolveSecrets expands the secret and env references in every value of a
// connector's config -- `{{secret.NAME}}`, `{{env.NAME}}` and the older
// spellings secrets.ExpandReferences still reads -- for the vhost the connector
// belongs to: that vhost's secrets, then the global manager, then (env only)
// the HERMOD_ENV_ variables. Every other {{ }} token is left for whatever
// resolves the value per message. The config passed in is not modified.
//
// A reference that resolves to nothing fails the connector, naming the field
// and the reference: building it with the literal token as a password or a
// host would only fail later, and less clearly.
func (r *Registry) resolveSecrets(ctx context.Context, vhost string, config map[string]string) (map[string]string, error) {
	if config == nil {
		return config, nil
	}
	mgr := r.vhostSecrets()
	resolved := make(map[string]string, len(config))
	var errs []error
	for k, v := range config {
		out, err := secrets.ExpandReferences(ctx, mgr, vhost, v)
		if err != nil {
			errs = append(errs, fmt.Errorf("config %q: %w", k, err))
			continue
		}
		resolved[k] = out
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return resolved, nil
}

// ResolveSecrets is resolveSecrets for a transport that checks a source's
// credentials itself, outside a running workflow (a chat source's endpoint).
// The config passed in is not modified.
func (r *Registry) ResolveSecrets(ctx context.Context, vhost string, config map[string]string) (map[string]string, error) {
	return r.resolveSecrets(ctx, vhost, config)
}

// requireNonCDCDelegate rejects a batch_sql source whose `source_id` names a
// CDC source. A batch_sql source holds no connection of its own -- it borrows
// the delegate's (see GetOrOpenDB) -- and what it runs over that connection is
// a whole query on a cron, which is the one thing a database already serving
// logical replication should not also be asked for. Where the delegate is a
// source node in the same workflow, it is worse than load: every row arrives
// twice, once streamed and once batched.
//
// The rule is hermod.SourceAllowsDirectQueries, shared with db_lookup.
//
// A delegate that cannot be resolved fails the source rather than waving it
// through. Treating a failed lookup as "no objection" would mean a transient
// storage error during a restart silently builds the CDC source this exists to
// refuse -- and a batch_sql whose delegate is gone has no connection to run
// against either way, so the only thing the old behaviour bought was a later,
// quieter failure once per cron tick.
func (r *Registry) requireNonCDCDelegate(ctx context.Context, cfg factory.SourceConfig) error {
	delegateID := cfg.Config["source_id"]
	if delegateID == "" {
		return nil
	}
	delegate, err := r.GetSourceConfig(ctx, delegateID)
	if err != nil {
		return fmt.Errorf("batch_sql source_id '%s' could not be resolved: %w", delegateID, err)
	}
	if hermod.SourceAllowsDirectQueries(delegate.Type, delegate.Config) {
		return nil
	}
	return fmt.Errorf("batch_sql requires a non-CDC source; disable CDC on source '%s' or point source_id at a non-CDC source (allowed exception: SQL Server)", delegate.Name)
}

func (r *Registry) createSource(ctx context.Context, cfg factory.SourceConfig) (hermod.Source, error) {
	resolved, err := r.resolveSecrets(ctx, cfg.VHost, cfg.Config)
	if err != nil {
		return nil, err
	}
	cfg.Config = resolved

	r.mu.Lock()
	logger := r.logger
	srcFactory := r.sourceFactory
	r.mu.Unlock()

	var src hermod.Source

	if cfg.Type == "batch_sql" {
		if err := r.requireNonCDCDelegate(ctx, cfg); err != nil {
			return nil, err
		}
		batchCfg := batchsql.Config{
			SourceID:          cfg.Config["source_id"],
			Cron:              cfg.Config["cron"],
			Queries:           cfg.Config["queries"],
			IncrementalColumn: cfg.Config["incremental_column"],
			Parameters:        cfg.Config["parameters"],
		}
		src = batchsql.NewBatchSQLSource(r, batchCfg)
	} else if cfg.Type == "form" {
		src = sourceform.NewFormSource(cfg.Config["path"], &formStorageAdapter{storage: r.store()})
	} else if srcFactory != nil {
		src, err = srcFactory(cfg)
	} else {
		src, err = factory.CreateSource(cfg)
	}

	if err == nil && logger != nil {
		if l, ok := src.(hermod.Loggable); ok {
			l.SetLogger(logger)
		}
	}
	return src, err
}

func (r *Registry) createSourceInternal(ctx context.Context, cfg factory.SourceConfig) (hermod.Source, error) {
	resolved, err := r.resolveSecrets(ctx, cfg.VHost, cfg.Config)
	if err != nil {
		return nil, err
	}
	cfg.Config = resolved

	var src hermod.Source

	if cfg.Type == "batch_sql" {
		if err := r.requireNonCDCDelegate(ctx, cfg); err != nil {
			return nil, err
		}
		batchCfg := batchsql.Config{
			SourceID:          cfg.Config["source_id"],
			Cron:              cfg.Config["cron"],
			Queries:           cfg.Config["queries"],
			IncrementalColumn: cfg.Config["incremental_column"],
			Parameters:        cfg.Config["parameters"],
		}
		src = batchsql.NewBatchSQLSource(r, batchCfg)
	} else if cfg.Type == "form" {
		src = sourceform.NewFormSource(cfg.Config["path"], &formStorageAdapter{storage: r.store()})
	} else if r.sourceFactory != nil {
		src, err = r.sourceFactory(cfg)
	} else {
		src, err = factory.CreateSource(cfg)
	}

	if err == nil {
		if r.logger != nil {
			if l, ok := src.(hermod.Loggable); ok {
				l.SetLogger(r.logger)
			}
		}
		// Set initial state if source is stateful
		if st, ok := src.(hermod.Stateful); ok && cfg.State != nil {
			st.SetState(cfg.State)
		}
		// Wrap in stateful source if it's a persistent source
		src = &statefulSource{
			Source:   src,
			registry: r,
			sourceID: cfg.ID,
		}
	}
	return src, err
}

func (r *Registry) createSink(ctx context.Context, cfg factory.SinkConfig) (hermod.Sink, error) {
	r.mu.Lock()
	logger := r.logger
	r.mu.Unlock()

	snk, err := r.createSinkInternal(ctx, cfg)
	if err == nil && logger != nil {
		if l, ok := snk.(hermod.Loggable); ok {
			l.SetLogger(logger)
		}
	}
	return snk, err
}

func (r *Registry) createSinkInternal(ctx context.Context, cfg factory.SinkConfig) (hermod.Sink, error) {
	resolved, err := r.resolveSecrets(ctx, cfg.VHost, cfg.Config)
	if err != nil {
		return nil, err
	}
	cfg.Config = resolved

	if cfg.Type == "txgroup" {
		return r.createTxGroupSink(ctx, cfg)
	}

	if cfg.Type == "failover" {
		primaryID := cfg.Config["primary_id"]
		fallbackIDsStr := cfg.Config["fallback_ids"]
		fallbackIDs := strings.Split(fallbackIDsStr, ",")

		primarySink, err := r.resolveAndCreateSink(ctx, primaryID)
		if err != nil {
			return nil, fmt.Errorf("failed to create primary sink %s: %w", primaryID, err)
		}

		strategy := cfg.Config["strategy"]
		if strategy == "" {
			strategy = "failover"
		}

		var fallbacks []hermod.Sink
		for _, id := range fallbackIDs {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			f, err := r.resolveAndCreateSink(ctx, id)
			if err != nil {
				return nil, fmt.Errorf("failed to create fallback sink %s: %w", id, err)
			}
			fallbacks = append(fallbacks, f)
		}
		return failover.NewFailoverSinkWithStrategy(primarySink, fallbacks, strategy), nil
	}

	if cfg.Type == "ml_dataset" {
		return r.createMLDatasetSink(cfg)
	}

	if r.sinkFactory != nil {
		return r.sinkFactory(cfg)
	}

	return factory.CreateSink(cfg)
}

// resolveAndCreateTxGroupMember builds one member of a transactional group.
//
// It deliberately does not go through createSinkInternal. That path applies the
// tracing and retry decorators, which forward Write and the discovery calls but
// not Begin, Commit, Prepare or CommitPrepared — so a decorated sink does not
// satisfy hermod.TwoPhaseCommit and the group rejects it. Every group built from
// stored configuration failed at startup for that reason, while the tests that
// construct sinks directly passed. See factory.CreateSinkForTransactionGroup for
// why forwarding through the decorators would be the wrong repair.
//
// The type is checked here as well, so an ineligible member is named plainly
// rather than reported as a missing interface.
func (r *Registry) resolveAndCreateTxGroupMember(ctx context.Context, id string) (hermod.Sink, error) {
	if r.store() == nil {
		return nil, errors.New("registry storage is not available")
	}
	dbSnk, err := r.GetSinkConfig(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get sink %s from storage: %w", id, err)
	}
	if !factory.SupportsTwoPhaseCommit(dbSnk.Type) {
		return nil, fmt.Errorf("sink %q is a %q sink, which cannot take part in two-phase commit; "+
			"a transactional group accepts only: %s",
			id, dbSnk.Type, strings.Join(factory.TwoPhaseCapableSinkTypes(), ", "))
	}
	if err := factory.CheckTwoPhaseMember(dbSnk.Type, dbSnk.Config); err != nil {
		return nil, fmt.Errorf("sink %q: %w", id, err)
	}
	// The secret and env references every other sink has expanded in
	// createSinkInternal; skipping that path must not skip this.
	resolved, err := r.resolveSecrets(ctx, dbSnk.VHost, dbSnk.Config)
	if err != nil {
		return nil, fmt.Errorf("sink %q: %w", id, err)
	}
	return factory.CreateSinkForTransactionGroup(factory.SinkConfig{
		ID:     dbSnk.ID,
		Type:   dbSnk.Type,
		VHost:  dbSnk.VHost,
		Config: resolved,
	})
}

func (r *Registry) resolveAndCreateSink(ctx context.Context, id string) (hermod.Sink, error) {
	if r.store() == nil {
		return nil, errors.New("registry storage is not available")
	}
	dbSnk, err := r.GetSinkConfig(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get sink %s from storage: %w", id, err)
	}
	snkCfg := factory.SinkConfig{
		ID:     dbSnk.ID,
		Type:   dbSnk.Type,
		VHost:  dbSnk.VHost,
		Config: dbSnk.Config,
	}
	return r.createSinkInternal(ctx, snkCfg)
}

func (r *Registry) SetConfig(cfg config.Config) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.config = cfg
}

// maxLookupCacheSize bounds the number of entries kept in the in-memory lookup
// cache so it cannot grow without limit and leak memory.
const MaxLookupCacheSize = 10000

// lookupCacheEntry is a cached value with an optional expiry time. A zero
// expiry means the entry never expires.
type lookupCacheEntry struct {
	value  any
	expiry time.Time
}

func (r *Registry) GetLookupCacheSize() (int, int) {
	r.lookupCacheMu.RLock()
	defer r.lookupCacheMu.RUnlock()
	return len(r.lookupCache), MaxLookupCacheSize
}

func (r *Registry) GetLookupCache(key string) (any, bool) {
	r.lookupCacheMu.RLock()
	entry, ok := r.lookupCache[key]
	r.lookupCacheMu.RUnlock()
	if !ok {
		return nil, false
	}
	if !entry.expiry.IsZero() && time.Now().After(entry.expiry) {
		// Lazily evict the expired entry.
		r.lookupCacheMu.Lock()
		if cur, still := r.lookupCache[key]; still && cur.expiry == entry.expiry {
			delete(r.lookupCache, key)
		}
		r.lookupCacheMu.Unlock()
		return nil, false
	}
	return entry.value, true
}

// SetLookupCache stores a value with an optional TTL. Expired entries are
// reclaimed lazily on read and during a bounded sweep on write, so no
// per-key goroutine is spawned (which previously leaked goroutines and memory
// under high lookup throughput).
func (r *Registry) SetLookupCache(key string, value any, ttl time.Duration) {
	var expiry time.Time
	if ttl > 0 {
		expiry = time.Now().Add(ttl)
	}

	r.lookupCacheMu.Lock()
	defer r.lookupCacheMu.Unlock()

	if _, exists := r.lookupCache[key]; !exists && len(r.lookupCache) >= MaxLookupCacheSize {
		r.evictLookupCacheLocked()
	}
	r.lookupCache[key] = lookupCacheEntry{value: value, expiry: expiry}
}

// evictLookupCacheLocked frees space in the lookup cache. It first drops all
// expired entries; if that is not enough it removes the entry with the nearest
// expiry (and, failing that, an arbitrary entry) to enforce the size bound.
// Callers must hold lookupCacheMu.
func (r *Registry) evictLookupCacheLocked() {
	now := time.Now()
	for k, e := range r.lookupCache {
		if !e.expiry.IsZero() && now.After(e.expiry) {
			delete(r.lookupCache, k)
		}
	}
	if len(r.lookupCache) < MaxLookupCacheSize {
		return
	}
	var victim string
	var victimExpiry time.Time
	for k, e := range r.lookupCache {
		if victim == "" || (!e.expiry.IsZero() && (victimExpiry.IsZero() || e.expiry.Before(victimExpiry))) {
			victim = k
			victimExpiry = e.expiry
		}
	}
	if victim != "" {
		delete(r.lookupCache, victim)
	}
}

// GetDB opens, or reuses, the pool for a connection that is not a stored
// source: the SQL builder's, a discovery call's. vhost is the vhost the
// connection belongs to, which its {{secret.NAME}} references are resolved
// in; with none, only the global secrets answer. The caller has already
// checked that the user may work in vhost.
func (r *Registry) GetDB(ctx context.Context, typeName, vhost string, config map[string]string) (*sql.DB, error) {
	return r.GetOrOpenDB(storage.Source{
		Type:   typeName,
		VHost:  vhost,
		Config: config,
	})
}

func (r *Registry) GetOrOpenDBByID(ctx context.Context, id string) (*sql.DB, string, error) {
	if r.store() == nil {
		return nil, "", errors.New("registry storage is not initialized")
	}
	src, err := r.GetSourceConfig(ctx, id)
	if err != nil {
		return nil, "", err
	}
	db, err := r.getOrOpenDB(ctx, src)
	return db, src.Type, err
}

func (r *Registry) GetSourceConfig(ctx context.Context, id string) (storage.Source, error) {
	if r.store() == nil {
		return storage.Source{}, errors.New("registry storage is not initialized")
	}

	r.sourceCacheMu.RLock()
	if src, ok := r.sourceCache[id]; ok {
		r.sourceCacheMu.RUnlock()
		return src, nil
	}
	r.sourceCacheMu.RUnlock()

	// One store read per id, shared by every concurrent caller. The read runs on
	// a context no single caller can cancel: on the first caller's context, one
	// cancelled message failed every message waiting on the same source with
	// its "context canceled", and cached nothing.
	v, err := r.calls.Do(ctx, "source:"+id, func(ctx context.Context) (any, error) {
		src, err := r.store().GetSource(ctx, id)
		if err != nil {
			return storage.Source{}, err
		}
		r.sourceCacheMu.Lock()
		r.sourceCache[id] = src
		r.sourceCacheMu.Unlock()
		return src, nil
	})

	if err != nil {
		return storage.Source{}, err
	}
	return v.(storage.Source), nil
}

func (r *Registry) GetSinkConfig(ctx context.Context, id string) (storage.Sink, error) {
	if r.store() == nil {
		return storage.Sink{}, errors.New("registry storage is not initialized")
	}

	r.sourceCacheMu.RLock()
	if snk, ok := r.sinkCache[id]; ok {
		r.sourceCacheMu.RUnlock()
		return snk, nil
	}
	r.sourceCacheMu.RUnlock()

	v, err := r.calls.Do(ctx, "sink:"+id, func(ctx context.Context) (any, error) {
		snk, err := r.store().GetSink(ctx, id)
		if err != nil {
			return storage.Sink{}, err
		}
		r.sourceCacheMu.Lock()
		r.sinkCache[id] = snk
		r.sourceCacheMu.Unlock()
		return snk, nil
	})

	if err != nil {
		return storage.Sink{}, err
	}
	return v.(storage.Sink), nil
}

func (r *Registry) UpdateSource(ctx context.Context, src storage.Source) error {
	if err := r.store().UpdateSource(ctx, src); err != nil {
		return err
	}
	r.sourceCacheMu.Lock()
	delete(r.sourceCache, src.ID)
	r.sourceCacheMu.Unlock()

	// The rows a lookup cached from this source were read under the old
	// configuration. SetLookupCache treats ttl <= 0 as "never expires" and the
	// editor leaves Cache TTL empty by default, so without this an edit is
	// invisible to every lookup already holding a row -- including the edit
	// that switches CDC on, which is meant to stop the lookup entirely.
	r.invalidateLookupCacheForSource(src.ID)
	return nil
}

// invalidateLookupCacheForSource drops every lookup row cached from one source
// and leaves the rest alone: those were read from sources nobody edited, and
// dropping them would make an unrelated edit a throughput cliff.
func (r *Registry) invalidateLookupCacheForSource(sourceID string) {
	if sourceID == "" {
		return
	}
	prefix := hermod.LookupCacheKeyPrefix(sourceID)

	r.lookupCacheMu.Lock()
	defer r.lookupCacheMu.Unlock()
	for k := range r.lookupCache {
		if strings.HasPrefix(k, prefix) {
			delete(r.lookupCache, k)
		}
	}
}

func (r *Registry) UpdateSink(ctx context.Context, snk storage.Sink) error {
	if err := r.store().UpdateSink(ctx, snk); err != nil {
		return err
	}
	r.sourceCacheMu.Lock()
	delete(r.sinkCache, snk.ID)
	r.sourceCacheMu.Unlock()
	return nil
}

func (r *Registry) UpdateSourceStatus(ctx context.Context, id string, status string) error {
	if err := r.store().UpdateSourceStatus(ctx, id, status); err != nil {
		return err
	}
	r.sourceCacheMu.Lock()
	delete(r.sourceCache, id)
	r.sourceCacheMu.Unlock()
	return nil
}

func (r *Registry) UpdateSinkStatus(ctx context.Context, id string, status string) error {
	if err := r.store().UpdateSinkStatus(ctx, id, status); err != nil {
		return err
	}
	r.sourceCacheMu.Lock()
	delete(r.sinkCache, id)
	r.sourceCacheMu.Unlock()
	return nil
}

// mergeData is traversal.MergeData: the one rule for how a node where
// branches meet combines what each branch brought it, shared with the live
// traversal so a preview merges the way the workflow does.
func (r *Registry) mergeData(dst, src map[string]any, strategy string) {
	traversal.MergeData(dst, src, strategy)
}

func (r *Registry) TestTransformationPipeline(ctx context.Context, transformations []storage.Transformation, msg hermod.Message) ([]hermod.Message, error) {
	results := make([]hermod.Message, len(transformations))
	// currentInput tracks the message state to be passed to the next transformation.
	// We start with a clone to avoid any side effects on the original input message.
	currentInput := msg.Clone()

	// Optimization: Pass a shared snapshot pointer in context to avoid redundant ToMap() calls
	// during the pipeline traversal. doApplyTransformation will update this pointer.
	var lastSnapshot map[string]any
	previewCtx, end := r.previewContext(ctx, ctx)
	defer end()
	pipelineCtx := context.WithValue(previewCtx, hermod.LastTraceSnapshotKey, &lastSnapshot)

	for i, t := range transformations {
		if currentInput == nil {
			results[i] = nil
			continue
		}

		res, err := r.applyTransformation(pipelineCtx, currentInput, t.Type, t.Config)
		if err != nil {
			// On error, we release all successfully created results so far,
			// and also the currentInput which is not in results yet.
			for _, m := range results {
				if m != nil {
					m.Release()
				}
			}
			if currentInput != nil {
				currentInput.Release()
			}
			return nil, err
		}

		results[i] = res
		if res != nil {
			// For the next step, we need a fresh clone because the next transformation
			// might modify it, and we want to preserve results[i] as a snapshot.
			currentInput = res.Clone()
		} else {
			currentInput = nil
		}
	}

	// currentInput was a clone of the last result (or nil), so we must release it
	// as it is not part of the returned results slice.
	if currentInput != nil {
		currentInput.Release()
	}

	return results, nil
}

type WorkflowStepResult struct {
	NodeID   string            `json:"node_id"`
	NodeType string            `json:"node_type"`
	Payload  map[string]any    `json:"payload,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
	Error    string            `json:"error,omitempty"`
	Filtered bool              `json:"filtered,omitempty"`
	// Skipped marks a node no message reached: every edge into it was on a
	// branch that was not taken. Filtered is set as well, which is how such a
	// node was reported before Skipped existed; Skipped is what tells it apart
	// from a node that was reached and emitted nothing.
	Skipped bool   `json:"skipped,omitempty"`
	Branch  string `json:"branch,omitempty"`
	// TakenEdges are the IDs of the edges this node's output travelled along:
	// the path the editor highlights. Empty for a node that emitted nothing.
	TakenEdges []string `json:"taken_edges,omitempty"`
}

func (r *Registry) applyTransformation(ctx context.Context, modifiedMsg hermod.Message, transType string, config map[string]any) (hermod.Message, error) {
	res, err := r.doApplyTransformation(ctx, modifiedMsg, transType, config)
	if err != nil {
		onError := getConfigString(config, "onError")
		statusField := getConfigString(config, "statusField")

		if statusField != "" {
			modifiedMsg.SetData(statusField, "error")
			modifiedMsg.SetData(statusField+"_error", err.Error())
		}

		switch onError {
		case "continue":
			return modifiedMsg, nil
		case "drop":
			return nil, nil
		default: // "fail"
			return res, err
		}
	} else {
		statusField := getConfigString(config, "statusField")
		if statusField != "" {
			modifiedMsg.SetData(statusField, "success")
		}
	}
	return res, nil
}

func (r *Registry) doApplyTransformation(ctx context.Context, modifiedMsg hermod.Message, transType string, config map[string]any) (hermod.Message, error) {
	if modifiedMsg == nil {
		return nil, nil
	}
	config, _, err := r.expandNodeConfig(ctx, modifiedMsg, config)
	if err != nil {
		return nil, err
	}

	// Try to use the new Transformer Registry
	if t, ok := transformer.Get(transType); ok {
		workflowID, _ := hermod.MetadataValue(modifiedMsg, "_hermod_workflow_id")
		tracingEnabled := workflowID != "" && r.shouldTrace(workflowID, modifiedMsg)

		var beforeData map[string]any
		if tracingEnabled {
			// Optimization: Reuse the snapshot from the previous transformation in the same pipeline
			if last, ok := ctx.Value(hermod.LastTraceSnapshotKey).(*map[string]any); ok && *last != nil {
				beforeData = *last
			} else {
				beforeData = modifiedMsg.ToMap()
			}
		}

		start := time.Now()

		// The registry and the state store, for transformers that look them up.
		// Already there on a running workflow's walk (withNodeContext).
		tctx := r.withNodeContext(ctx)
		res, err := t.Transform(tctx, modifiedMsg, config)

		// Record trace step with before/after snapshots. A busy answer the
		// engine is about to wait out is not recorded: it is not the step's
		// result, and recorded as an error it made a run whose lookup waited
		// its turn and then succeeded read as failed on the Runs tab.
		if tracingEnabled && !waitedOut(ctx, err) {
			var afterData map[string]any
			if res != nil {
				afterData = res.ToMap()
			}
			mID := modifiedMsg.ID()

			// Optimization: Update the snapshot in context for the next step in the pipeline
			if last, ok := ctx.Value(hermod.LastTraceSnapshotKey).(*map[string]any); ok {
				*last = afterData
			}

			// Record asynchronously to avoid blocking the pipeline.
			// Bounding trace goroutines ensures system stability under heavy load.
			select {
			case r.backgroundTasks <- struct{}{}:
				go func(wID, id string, bData, aData map[string]any, tStart time.Time, tErr error) {
					defer func() { <-r.backgroundTasks }()
					step := hermod.TraceStep{
						NodeID:    transType,
						Timestamp: tStart,
						Duration:  time.Since(tStart),
						Before:    bData,
						After:     aData,
					}
					if tErr != nil {
						step.Error = tErr.Error()
					}
					// Use a background context to ensure recording finishes even if the
					// main workflow node finishes first.
					r.RecordStep(context.Background(), wID, id, step)
				}(workflowID, mID, beforeData, afterData, start, err)
			default:
				// Dropping trace step due to background task pressure
			}
		}

		// Record PII discoveries for compliance dashboard
		if transType == "mask" && res != nil {
			// Clone the message before background processing to avoid data races
			// with subsequent nodes that might modify the original message.
			resClone := res.Clone()
			select {
			case r.backgroundTasks <- struct{}{}:
				go func() {
					defer func() { <-r.backgroundTasks }()
					r.recordPIIDiscoveries(resClone, config)
				}()
			default:
				resClone.Release()
			}
		}

		return res, err
	}

	// Nothing is registered under this name.
	//
	// This used to return the message untouched. Every real transformation is
	// in the registry, and workflow validation does not check the type either,
	// so the only thing that reached here was a typo — and the consequence was
	// that messages flowed through untransformed, with no error and nothing in
	// the logs. The pipeline reported healthy while writing unmasked, unmapped
	// or unconverted rows to the destination.
	//
	// Failing is the honest answer, and applyTransformation already offers the
	// escape hatch: a workflow that genuinely wants a no-op can set
	// onError: "continue".
	return nil, fmt.Errorf("unknown transformation type %q: no transformer is registered under that name", transType)
}

// waitedOut reports whether err is a busy answer that the engine running the
// workflow will wait out (see waitOutBusyStep), rather than the step's result.
func waitedOut(ctx context.Context, err error) bool {
	if !errors.Is(err, hermod.ErrBusy) {
		return false
	}
	_, ok := hermod.BusyWaiterFrom(ctx)
	return ok
}

func (r *Registry) shouldTrace(workflowID string, msg hermod.Message) bool {
	if msg == nil {
		return false
	}
	r.mu.RLock()
	ae, ok := r.engines[workflowID]
	r.mu.RUnlock()
	if !ok || ae.workflow.TraceSampleRate <= 0 {
		return false
	}
	if ae.workflow.TraceSampleRate >= 1.0 {
		return true
	}
	// Use deterministic sampling based on Message ID (same as Engine.RecordTraceStep)
	h := fnv.New32a()
	_, _ = h.Write([]byte(msg.ID()))
	sampleValue := float64(h.Sum32()) / float64(0xFFFFFFFF)
	return sampleValue <= ae.workflow.TraceSampleRate
}

func (r *Registry) recordPIIDiscoveries(msg hermod.Message, config map[string]any) {
	if msg == nil {
		return
	}
	defer msg.Release()

	data := msg.DataRef()
	if data == nil {
		return
	}

	foundTypes := make(map[string]int)
	field, _ := config["field"].(string)

	if field == "*" || field == "" {
		r.scanForPII(data, foundTypes)
	} else {
		val := evaluator.EvaluateField(msg, field)
		if s, ok := val.(string); ok {
			types := transformer.PIIEngine().Discover(s)
			for _, t := range types {
				foundTypes[t]++
			}
		}
	}

	if len(foundTypes) > 0 {
		workflowID, _ := hermod.MetadataValue(msg, "_hermod_workflow_id")
		if workflowID == "" {
			return
		}

		r.piiStatsMu.Lock()
		stats, ok := r.piiStats[workflowID]
		if !ok {
			stats = &PIIStats{Discoveries: make(map[string]uint64)}
			r.piiStats[workflowID] = stats
		}
		for t, count := range foundTypes {
			stats.Discoveries[t] += uint64(count)
		}
		stats.LastUpdated = time.Now()
		r.piiStatsMu.Unlock()
	}
}

func (r *Registry) scanForPII(data map[string]any, found map[string]int) {
	for _, v := range data {
		switch val := v.(type) {
		case string:
			types := transformer.PIIEngine().Discover(val)
			for _, t := range types {
				found[t]++
			}
		case map[string]any:
			r.scanForPII(val, found)
		case []any:
			for _, item := range val {
				if m, ok := item.(map[string]any); ok {
					r.scanForPII(m, found)
				} else if s, ok := item.(string); ok {
					types := transformer.PIIEngine().Discover(s)
					for _, t := range types {
						found[t]++
					}
				}
			}
		}
	}
}

func (r *Registry) GetEngine(id string) (*pkgengine.Engine, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ae, ok := r.engines[id]
	if !ok {
		return nil, false
	}
	return ae.engine, true
}

func (r *Registry) IsEngineRunning(id string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.engines[id]
	return ok
}

// GetWorkflowHealth returns a real-time health summary for a running workflow.
func (r *Registry) GetWorkflowHealth(id string) (storage.WorkflowHealth, bool) {
	r.mu.RLock()
	ae, ok := r.engines[id]
	r.mu.RUnlock()

	if !ok {
		return storage.WorkflowHealth{}, false
	}

	status := ae.engine.GetStatus()

	health := storage.WorkflowHealth{
		WorkflowID: id,
		Status:     "healthy",
		Uptime:     time.Since(ae.startTime),
		Processed:  status.ProcessedCount,
		Errors:     status.DeadLetterCount,
		MPS:        status.Throughput,
		Lag:        status.Lag,
		Latency:    status.AvgLatency,
	}

	if status.EngineStatus == "error" || status.SourceStatus == "error" {
		health.Status = "error"
		health.Issues = append(health.Issues, fmt.Sprintf("Engine or source reported error state (source: %s, engine: %s)", status.SourceStatus, status.EngineStatus))
	}

	if status.ProcessedCount > 0 && status.DeadLetterCount > 0 {
		errorRate := float64(status.DeadLetterCount) / float64(status.ProcessedCount+status.DeadLetterCount)
		if errorRate > 0.1 {
			if health.Status != "error" {
				health.Status = "degraded"
			}
			health.Issues = append(health.Issues, fmt.Sprintf("High DLQ rate detected: %.1f%%", errorRate*100))
		}
	}

	return health, true
}

func (r *Registry) GetAllStatuses() []telemetry.StatusUpdate {
	r.mu.RLock()
	defer r.mu.RUnlock()

	statuses := make([]telemetry.StatusUpdate, 0, len(r.engines))
	for _, ae := range r.engines {
		statuses = append(statuses, ae.engine.GetStatus())
	}
	return statuses
}

func (r *Registry) GetWorkflowStatus(id string) (telemetry.StatusUpdate, bool) {
	r.mu.RLock()
	ae, ok := r.engines[id]
	r.mu.RUnlock()
	if !ok {
		return telemetry.StatusUpdate{}, false
	}
	return ae.engine.GetStatus(), true
}

func (r *Registry) GetDashboardStats(ctx context.Context, vhost string) (storage.DashboardStats, error) {
	if r.store() == nil {
		return storage.DashboardStats{
			Uptime: int64(time.Since(r.startTime).Seconds()),
		}, nil
	}

	stats, err := r.store().GetDashboardStats(ctx, vhost)
	if err != nil {
		return stats, err
	}

	// Enrich with local uptime and real-time throughput
	stats.Uptime = int64(time.Since(r.startTime).Seconds())

	live := aggregateEngineTelemetry(r.engineStatuses(vhost))
	stats.Throughput += live.Throughput
	stats.AvgLatencyMs = live.AvgLatencyMs
	stats.Backpressure = live.Backpressure
	stats.CircuitBreakersOpen = live.CircuitBreakersOpen

	// For TotalLag, if it's 0 in DB (not supported yet by all workers),
	// we fall back to local engines to at least show something.
	if stats.TotalLag == 0 {
		stats.TotalLag = live.Lag
	}

	stats.ErrorRate = deriveErrorRate(stats.TotalProcessed, stats.TotalErrors)

	return stats, nil
}

func (r *Registry) GetWorkflowConfig(id string) (storage.Workflow, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ae, ok := r.engines[id]
	if !ok || !ae.isWorkflow {
		return storage.Workflow{}, false
	}
	if ae.saved.ID != "" {
		return ae.saved, true
	}
	return ae.workflow, true
}

func (r *Registry) GetSourceConfigs(id string) ([]factory.SourceConfig, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ae, ok := r.engines[id]
	if !ok {
		return nil, false
	}
	return ae.srcConfigs, true
}

func (r *Registry) GetSinkConfigs(id string) ([]factory.SinkConfig, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ae, ok := r.engines[id]
	if !ok {
		return nil, false
	}
	return ae.snkConfigs, true
}

func (r *Registry) getNodeName(node storage.WorkflowNode) string {
	if label, ok := node.Config["label"].(string); ok && label != "" {
		return fmt.Sprintf("%s (%s)", label, node.ID)
	}
	return node.ID
}

// checkWorkflowGraph is what makes a workflow a graph the engine can walk: at
// least one source, no cycle reachable from one, and no edge naming a node that
// does not exist. It reports whether a sink is reachable rather than requiring
// one, because a partial simulation previews a workflow that has no sink yet.
func (r *Registry) checkWorkflowGraph(wf storage.Workflow) (hasSink bool, err error) {
	walk := newGraphWalk(r, wf)
	if len(walk.sources) == 0 {
		return false, errors.New("workflow must have at least one source node")
	}
	for _, sn := range walk.sources {
		if err := walk.visit(sn.ID); err != nil {
			return false, err
		}
	}
	if err := walk.checkEdges(wf.Edges); err != nil {
		return false, err
	}
	return walk.hasSink, nil
}

// graphWalk is a depth-first walk from the sources that finds cycles and
// notes whether a sink is reachable.
type graphWalk struct {
	r       *Registry
	nodes   map[string]*storage.WorkflowNode
	sources []*storage.WorkflowNode
	adj     map[string][]string
	state   map[string]int // 0: unvisited, 1: visiting, 2: visited
	hasSink bool
}

func newGraphWalk(r *Registry, wf storage.Workflow) *graphWalk {
	g := &graphWalk{
		r:     r,
		nodes: make(map[string]*storage.WorkflowNode, len(wf.Nodes)),
		adj:   make(map[string][]string),
		state: make(map[string]int),
	}
	for i := range wf.Nodes {
		g.nodes[wf.Nodes[i].ID] = &wf.Nodes[i]
		if wf.Nodes[i].Type == "source" {
			g.sources = append(g.sources, &wf.Nodes[i])
		}
	}
	for _, edge := range wf.Edges {
		g.adj[edge.SourceID] = append(g.adj[edge.SourceID], edge.TargetID)
	}
	return g
}

func (g *graphWalk) visit(id string) error {
	g.state[id] = 1
	for _, next := range g.adj[id] {
		switch g.state[next] {
		case 1:
			return g.cycleAt(next)
		case 0:
			if err := g.visit(next); err != nil {
				return err
			}
		}
	}
	g.state[id] = 2
	if node := g.nodes[id]; node != nil && node.Type == "sink" {
		g.hasSink = true
	}
	return nil
}

func (g *graphWalk) cycleAt(id string) error {
	if node := g.nodes[id]; node != nil {
		return fmt.Errorf("cycle detected at node %s", g.r.getNodeName(*node))
	}
	return fmt.Errorf("cycle detected at node %s", id)
}

// checkEdges refuses an edge naming a node the workflow does not have.
func (g *graphWalk) checkEdges(edges []storage.WorkflowEdge) error {
	for _, edge := range edges {
		if g.nodes[edge.SourceID] == nil {
			return fmt.Errorf("edge %s refers to missing source node %s", edge.ID, edge.SourceID)
		}
		if g.nodes[edge.TargetID] == nil {
			return fmt.Errorf("edge %s refers to missing target node %s", edge.ID, edge.TargetID)
		}
	}
	return nil
}

func (r *Registry) ValidateWorkflow(ctx context.Context, wf storage.Workflow) error {
	// 0. A sub-flow runs inside its callers, never alone; a caller is checked
	// with its sub-flows spliced in, so nothing below can be got around by
	// moving a step into one.
	if subflow.IsSubflow(wf) {
		return errSubflowStarted
	}
	wf, err := r.ExpandSubflows(ctx, wf)
	if err != nil {
		return err
	}

	// 1. Check if all nodes are configured and exist
	if err := r.checkNodeRefs(ctx, wf.Nodes); err != nil {
		return err
	}

	// 2-5. The graph itself: a source, no cycle, no edge to nowhere.
	hasSink, err := r.checkWorkflowGraph(wf)
	if err != nil {
		return err
	}
	if !hasSink {
		return errors.New("no sink node reachable from any source")
	}

	// 6. Sink nodes that commit together: at least two per transaction, each a
	// database that can prepare one.
	if err := r.checkCommitTogether(ctx, wf); err != nil {
		return err
	}

	// 7. A transactional Kafka sink fed by a Kafka source must be the only sink.
	if err := r.checkKafkaExactlyOnce(ctx, wf); err != nil {
		return err
	}

	// 8. DLQ Prioritization requirements
	if err := r.checkDLQPrioritization(ctx, wf); err != nil {
		return err
	}

	// 9. A step that reads a secret the vhost does not have, or an AI step
	// whose connection the vhost does not have or does not allow.
	return r.CheckStepSecrets(ctx, wf)
}

// checkNodeRefs requires every source and sink node to name a record that
// exists.
func (r *Registry) checkNodeRefs(ctx context.Context, nodes []storage.WorkflowNode) error {
	for _, node := range nodes {
		var err error
		switch node.Type {
		case "source":
			err = r.checkNodeRef(node, "source", func(id string) error {
				_, err := r.GetSourceConfig(ctx, id)
				return err
			})
		case "sink":
			err = r.checkNodeRef(node, "sink", func(id string) error {
				_, err := r.GetSinkConfig(ctx, id)
				return err
			})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *Registry) checkNodeRef(node storage.WorkflowNode, kind string, lookup func(id string) error) error {
	if node.RefID == "" || node.RefID == "new" {
		return fmt.Errorf("%s node %s is not configured", kind, r.getNodeName(node))
	}
	if r.store() == nil {
		return nil
	}
	if err := lookup(node.RefID); err != nil {
		return fmt.Errorf("%s node %s refers to missing %s %s: %w", kind, r.getNodeName(node), kind, node.RefID, err)
	}
	return nil
}

// checkDLQPrioritization warns, for a workflow that replays its dead letters
// each time it starts, about each sink that would see a message twice.
func (r *Registry) checkDLQPrioritization(ctx context.Context, wf storage.Workflow) error {
	if !wf.PrioritizeDLQ || r.store() == nil {
		return nil
	}
	r.warnSinksWithoutIdempotency(ctx, wf)
	return nil
}

// warnSinksWithoutIdempotency logs each sink that would see re-processed
// messages twice.
func (r *Registry) warnSinksWithoutIdempotency(ctx context.Context, wf storage.Workflow) {
	for _, node := range wf.Nodes {
		if node.Type != "sink" {
			continue
		}
		snk, err := r.GetSinkConfig(ctx, node.RefID)
		if err == nil && snk.Config["enable_idempotency"] != "true" {
			r.logger.Warn("Workflow replays its dead letters on startup but sink does not have idempotency enabled; enable idempotency to avoid side effects during re-processing", "workflow_id", wf.ID, "sink_id", snk.ID)
		}
	}
}

func (r *Registry) GetPIIStats() map[string]*PIIStats {
	r.piiStatsMu.RLock()
	defer r.piiStatsMu.RUnlock()

	// Return a copy
	res := make(map[string]*PIIStats)
	maps.Copy(res, r.piiStats)
	return res
}

func (r *Registry) GetDQScorer() *governance.Scorer {
	return r.dqScorer
}

func (r *Registry) TriggerSnapshot(ctx context.Context, sourceID string, tables ...string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	triggered := false
	var lastErr error
	foundNotSnap := false

	for _, ae := range r.engines {
		source := ae.engine.GetSource()
		if source == nil {
			continue
		}

		// Check if it's a multiSource (workflows)
		if ms, ok := source.(*multiSource); ok {
			for _, ss := range ms.sources {
				if ss.sourceID == sourceID {
					if snappable, ok := ss.source.(hermod.Snapshottable); ok {
						if err := snappable.Snapshot(ctx, tables...); err != nil {
							lastErr = err
						} else {
							triggered = true
						}
					} else {
						foundNotSnap = true
					}
				}
			}
		} else {
			// Check if it's a direct source (if we support that)
			// We need to know the source ID for this engine if it's not a workflow
			// activeEngine has srcConfigs
			for _, cfg := range ae.srcConfigs {
				if cfg.ID == sourceID {
					if snappable, ok := source.(hermod.Snapshottable); ok {
						if err := snappable.Snapshot(ctx, tables...); err != nil {
							lastErr = err
						} else {
							triggered = true
						}
					} else {
						foundNotSnap = true
					}
				}
			}
		}
	}

	if lastErr != nil {
		return lastErr
	}
	if triggered {
		return nil
	}
	if foundNotSnap {
		return fmt.Errorf("source %s does not support manual snapshots", sourceID)
	}
	// Provide a clearer message: snapshots require the source to be part of a running workflow engine.
	// This often happens when trying to trigger a snapshot before starting the workflow.
	return fmt.Errorf("source %s is not currently running in any engine. Start the workflow that uses this source and try again", sourceID)
}

func parseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}

	if before, ok := strings.CutSuffix(s, "d"); ok {
		val := before
		f, err := strconv.ParseFloat(val, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid duration %s: %w", s, err)
		}
		return time.Duration(f * float64(24*time.Hour)), nil
	}

	return time.ParseDuration(s)
}

func (r *Registry) IsResourceInUse(ctx context.Context, resourceID string, excludeID string, isSource bool) bool {
	// 1. Check local running engines (Immediate Source of Truth for this node)
	r.mu.Lock()
	for id, ae := range r.engines {
		if id == excludeID {
			continue
		}
		if isSource {
			for _, cfg := range ae.srcConfigs {
				if cfg.ID == resourceID {
					r.mu.Unlock()
					return true
				}
			}
		} else {
			for _, cfg := range ae.snkConfigs {
				if cfg.ID == resourceID {
					r.mu.Unlock()
					return true
				}
			}
		}
	}
	r.mu.Unlock()

	// 2. Fallback to Storage (to see if other workers are using it)
	if r.store() == nil {
		return false
	}
	active := true
	wfs, _, err := r.store().ListWorkflows(ctx, storage.CommonFilter{Active: &active})
	if err != nil {
		// FAIL-SAFE: If we can't reach storage, assume it is in use.
		// This prevents the health checker from disrupting potentially active workflows.
		return true
	}

	for _, wf := range wfs {
		if wf.ID != excludeID {
			for _, node := range wf.Nodes {
				if isSource && node.Type == "source" && node.RefID == resourceID {
					return true
				} else if !isSource && node.Type == "sink" && node.RefID == resourceID {
					return true
				}
			}
		}
	}

	return false
}

type formStorageAdapter struct {
	storage interfaces.RegistryStorage
}

func (a *formStorageAdapter) CreateFormSubmission(ctx context.Context, sub sourceform.FormSubmission) error {
	if a.storage == nil {
		return nil
	}
	return a.storage.CreateFormSubmission(ctx, storage.FormSubmission{
		ID:        sub.ID,
		Timestamp: sub.Timestamp,
		Path:      sub.Path,
		Data:      sub.Data,
		Status:    sub.Status,
	})
}

func (a *formStorageAdapter) ListFormSubmissions(ctx context.Context, filter sourceform.FormSubmissionFilter) ([]sourceform.FormSubmission, int, error) {
	if a.storage == nil {
		return nil, 0, nil
	}
	subs, total, err := a.storage.ListFormSubmissions(ctx, storage.FormSubmissionFilter{
		Page:   filter.Page,
		Limit:  filter.Limit,
		Path:   filter.Path,
		Status: filter.Status,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]sourceform.FormSubmission, len(subs))
	for i, s := range subs {
		res[i] = sourceform.FormSubmission{
			ID:        s.ID,
			Timestamp: s.Timestamp,
			Path:      s.Path,
			Data:      s.Data,
			Status:    s.Status,
		}
	}
	return res, total, nil
}

func (a *formStorageAdapter) UpdateFormSubmissionStatus(ctx context.Context, id string, status string) error {
	if a.storage == nil {
		return nil
	}
	return a.storage.UpdateFormSubmissionStatus(ctx, id, status)
}

func (r *Registry) GetSource(ctx context.Context, id string) (storage.Source, error) {
	return r.GetSourceConfig(ctx, id)
}
