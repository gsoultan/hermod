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
	"strings"
	"time"
)

var (
	ErrNotSupported = errors.New("not supported")

	// ErrPermanent marks a sink failure another attempt cannot fix: the
	// destination refused this message for what it is — too large, addressed
	// to a device that no longer exists — not because it could not be reached.
	//
	// The retry layers stop on it, so the message goes to the dead-letter sink
	// on the first refusal instead of after the whole retry budget, and the
	// circuit breaker does not count it: a refusal about one message says
	// nothing about the sink's health. A sink reports it by wrapping it with
	// %w, or with an error type whose Is method matches it.
	ErrPermanent = errors.New("permanent failure")

	// ErrBusy marks a failure that says the destination is up but has no room
	// right now: a pool with no free connection, too many clients, a rate
	// limit, a 429 or a 503. Waiting fixes it, and nothing else does.
	//
	// The engine waits it out: it does not count against the retry budget or
	// the circuit breaker, and the sink shows "waiting" rather than an error.
	// A sink reports it by wrapping it with %w, or with Busy when the
	// destination said how long to wait.
	ErrBusy = errors.New("busy")
)

// Busy is a busy answer that says how long to wait, such as a 429 or 503
// with Retry-After. It matches ErrBusy.
type Busy struct {
	Err        error
	RetryAfter time.Duration
	// Holders are Hermod's own queries that held the database's connections
	// when the answer was given, for the run to show what a step waited
	// behind. Empty when the answer cannot tell.
	Holders []Holder
	// Explain, when set, returns Holders with what each query's plan says
	// (Holder.Verdict, Holder.Findings). It asks the database, so it is not
	// run when the answer is made: AddStepWait runs it once for the step that
	// waited, on that step's context. Nil when the holders' plans cannot be read.
	Explain func(context.Context) []Holder
	// Self, when set, reads the plan of the waiting step's own query, for a
	// step whose query can be what keeps it slow once it gets its connection
	// (a DB Lookup). Run like Explain: once, by AddStepWait. Nil otherwise.
	Self func(context.Context) *Holder
}

func (b *Busy) Error() string {
	if b.Err == nil {
		return ErrBusy.Error()
	}
	return b.Err.Error()
}

func (b *Busy) Unwrap() error { return b.Err }

// Is matches ErrBusy.
func (b *Busy) Is(target error) bool { return target == ErrBusy }

// RetryAfter is how long a busy answer asked to be left alone, when it said.
func RetryAfter(err error) (time.Duration, bool) {
	var b *Busy
	if errors.As(err, &b) && b.RetryAfter > 0 {
		return b.RetryAfter, true
	}
	return 0, false
}

// Operation defines the type of CDC operation.
type Operation string

const (
	OpCreate   Operation = "create"
	OpUpdate   Operation = "update"
	OpDelete   Operation = "delete"
	OpSnapshot Operation = "snapshot"
)

// SinkOperationMode defines how a sink should treat incoming messages.
type SinkOperationMode string

const (
	SinkOpModeAuto   SinkOperationMode = "auto"   // Follow message operation
	SinkOpModeInsert SinkOperationMode = "insert" // Always insert
	SinkOpModeUpsert SinkOperationMode = "upsert" // Always upsert/merge
	SinkOpModeUpdate SinkOperationMode = "update" // Always update
	SinkOpModeDelete SinkOperationMode = "delete" // Always delete
)

// Message represents a generic message structure.
// Using interface to allow different message implementations.
type Message interface {
	ID() string
	Operation() Operation
	Table() string
	Schema() string
	Before() []byte
	After() []byte
	Payload() []byte // Primary data payload
	Metadata() map[string]string
	Data() map[string]any
	MetadataRef() map[string]string
	DataRef() map[string]any
	SetMetadata(key, value string)
	SetData(key string, value any)
	Clone() Message
	ToMap() map[string]any
	ClearPayloads()
	Retain()
	Release()
}

// Producer defines the interface for sending messages.
type Producer interface {
	Produce(ctx context.Context, msg Message) error
	Close() error
}

// Consumer defines the interface for receiving messages.
type Consumer interface {
	Consume(ctx context.Context, handler Handler) error
	Close() error
}

// Source defines the interface for reading data from a CDC source.
type Source interface {
	Read(ctx context.Context) (Message, error)
	Ack(ctx context.Context, msg Message) error
	Ping(ctx context.Context) error
	Close() error
}

// ReadyChecker is an optional interface for sources that support deep readiness checks.
type ReadyChecker interface {
	IsReady(ctx context.Context) error
}

// Discoverer defines an optional interface for discovering databases and tables.
type Discoverer interface {
	DiscoverDatabases(ctx context.Context) ([]string, error)
	DiscoverTables(ctx context.Context) ([]string, error)
}

// LagReporter defines an optional interface for reporting source lag.
type LagReporter interface {
	GetLag(ctx context.Context) (uint64, error)
}

// SlotLag is how far one replication slot is behind its server: the bytes of
// change log written since the position its reader last confirmed.
type SlotLag struct {
	Slot  string
	Bytes uint64
}

// SlotLagReporter is an optional interface for sources that read through a
// named replication slot. GetLag gives one number for a whole workflow; this
// says which slot each part of it belongs to.
type SlotLagReporter interface {
	// SlotLags returns what the last GetLag measured and asks the server
	// nothing. A slot whose lag could not be measured is left out.
	SlotLags() []SlotLag
}

// PendingWorkReporter is an optional interface for sources that can say
// precisely whether they are still owed acknowledgements.
//
// It exists because replication lag does not answer that question. Lag measures
// the distance between the server's current WAL position and the position this
// pipeline has confirmed, and the server's position advances on every write
// anywhere on that instance — including databases and tables this workflow does
// not follow. An idle workflow attached to a busy server therefore reports lag
// that grows without limit and never returns to zero, which is indistinguishable
// from a wedge if lag is all you look at. What distinguishes them is whether the
// source actually handed over messages that were never acknowledged.
type PendingWorkReporter interface {
	// PendingWork reports whether the source has delivered messages that have
	// not been acknowledged yet. known is false when the source cannot tell,
	// so callers fall back to their own signals rather than concluding that
	// nothing is outstanding — a distinction wrappers need, since a decorator
	// implements this interface on behalf of sources that may not.
	PendingWork() (pending bool, known bool)
}

// StreamLivenessReporter is an optional interface for sources that hold a
// long-lived, server-pushed stream open — a logical replication connection
// above all.
//
// Such a stream is expected to deliver something at a known cadence even when
// there are no changes to send: PostgreSQL emits a keepalive on an idle
// replication connection every wal_sender_timeout/2. That makes silence
// measurable evidence rather than an absence of evidence, and it is the only
// signal that distinguishes a source which has stopped delivering from one
// which simply has nothing to deliver. Every other indicator the engine has —
// buffer depth, sink queues, processed counts — sees only work the source has
// already handed over, so a stream wedged upstream of them is invisible.
type StreamLivenessReporter interface {
	// LastStreamActivity reports when anything was last received on the
	// stream, keepalives included. A zero time means the stream has not
	// started, which is not a fault.
	LastStreamActivity() time.Time
	// StreamSilenceThreshold is how long silence must last before it is a
	// fault. Zero disables the check — appropriate when the server is
	// configured not to send keepalives at all (wal_sender_timeout = 0).
	StreamSilenceThreshold() time.Duration
}

// ColumnDiscoverer defines an optional interface for discovering columns of a table.
type ColumnDiscoverer interface {
	DiscoverColumns(ctx context.Context, table string) ([]ColumnInfo, error)
}

// ReplicationDiscoverer is an optional interface for CDC sources (e.g. PostgreSQL)
// that can enumerate existing logical replication slots and publications so the
// user can choose an existing one or decide to create a new one.
type ReplicationDiscoverer interface {
	DiscoverReplicationSlots(ctx context.Context) ([]ReplicationSlotInfo, error)
	DiscoverPublications(ctx context.Context) ([]PublicationInfo, error)
}

// ReplicationSlotInfo describes an existing logical replication slot.
type ReplicationSlotInfo struct {
	Name     string `json:"name"`
	Plugin   string `json:"plugin"`
	SlotType string `json:"slot_type"`
	Database string `json:"database"`
	Active   bool   `json:"active"`
}

// PublicationInfo describes an existing publication and the tables it covers.
type PublicationInfo struct {
	Name      string   `json:"name"`
	AllTables bool     `json:"all_tables"`
	Tables    []string `json:"tables"`
}

type ColumnInfo struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	IsNullable bool   `json:"is_nullable"`
	IsPK       bool   `json:"is_pk"`
	IsIdentity bool   `json:"is_identity"`
	Default    string `json:"default"`
}

// RunFinisher is an optional interface for a source that needs to know when
// the engine has finished with a message it read, whatever became of it: ok is
// true when the message was delivered, or the workflow ran and had nothing to
// deliver, and false when it failed or was parked in the dead letter.
//
// It is not Ack. Ack means "do not hand this over again", and the engine also
// calls it after parking a message; a failed message that was not parked is
// not acknowledged at all. A scheduled source needs to hear about every
// message, and to tell success from the rest.
//
// It reports whether the source acted on it. A decorator passes the call on
// and so implements this whatever it wraps; the answer is how the layers
// above it know that something underneath changed, such as state to save.
type RunFinisher interface {
	RunFinished(msg Message, ok bool) bool
}

// Stateful defines an optional interface for sources and sinks that have persistent state.
type Stateful interface {
	GetState() map[string]string
	SetState(state map[string]string)
}

// Sampler defines an optional interface for fetching a sample record from a table.
type Sampler interface {
	Sample(ctx context.Context, table string) (Message, error)
}

// Browser defines an optional interface for browsing multiple records from a table.
type Browser interface {
	Browse(ctx context.Context, table string, limit int) ([]Message, error)
}

// Snapshottable defines an optional interface for sources that support manual snapshots.
type Snapshottable interface {
	Snapshot(ctx context.Context, tables ...string) error
}

// SQLExecutor is an interface for sources and sinks that can execute arbitrary SQL queries.
type SQLExecutor interface {
	ExecuteSQL(ctx context.Context, query string) ([]map[string]any, error)
}

type Sink interface {
	Write(ctx context.Context, msg Message) error
	Ping(ctx context.Context) error
	Close() error
}

// BatchSink is an optional interface for sinks that support batch writes.
type BatchSink interface {
	Sink
	WriteBatch(ctx context.Context, msgs []Message) error
}

// IdempotencyReporter is an optional interface for sinks to report whether the
// last successful Write/WriteBatch resulted in a deduplicated (skipped) write
// and/or a payload conflict. Engines can use this to emit standardized metrics.
type IdempotencyReporter interface {
	// LastWriteIdempotent returns true when the latest write was treated as a
	// duplicate (no-op), and true for conflict when a key collision with a
	// differing payload was detected (when supported by the sink).
	LastWriteIdempotent() (dedup bool, conflict bool)
}

// ValidatingSink is an optional interface for sinks that support pre-write validation.
type ValidatingSink interface {
	Sink
	Validate(ctx context.Context, msg Message) error
}

// BundleValidatingSink is an optional interface for sinks that judge an event
// as a whole before any of it is written.
//
// rows is every row one event produced for this sink, as the engine bundles
// them. An error refuses the event: none of its rows is written, and the engine
// parks all of them in the dead-letter sink, with the error as the reason, or,
// without one, leaves the event unacknowledged. A transactional group that
// requires a row for every database is the case this exists for: it can only
// tell that a row is missing by looking at the event, and by the time rows are
// batched the events are no longer told apart.
type BundleValidatingSink interface {
	Sink
	ValidateBundle(ctx context.Context, rows []Message) error
}

// Transactional is an optional interface for sources and sinks that support atomic transactions.
type Transactional interface {
	Begin(ctx context.Context) error
	Commit(ctx context.Context) error
	Rollback(ctx context.Context) error
}

// TwoPhaseCommitPreflight is an optional interface for participants that can
// check, before any data moves, whether real two-phase commit is actually
// available to them.
//
// It exists because "implements TwoPhaseCommit" is not the same as "can honour
// it right now". A PostgreSQL sink behind a transaction pooler cannot use
// PREPARE TRANSACTION at all — the in-doubt transaction has to be resolved on
// the backend that created it, which a pooler cannot guarantee — and PostgreSQL
// ships with max_prepared_transactions = 0, which makes PREPARE fail outright.
//
// Without this check those cases surface as a mid-batch failure at best, and at
// worst as a participant that quietly commits when asked to prepare: the
// coordinator then believes it can still roll back, and the transaction
// silently diverges. A participant that cannot guarantee the contract should
// say so here and be refused at start-up.
type TwoPhaseCommitPreflight interface {
	// PreflightTwoPhaseCommit returns nil only if a later Prepare would give a
	// genuinely in-doubt, resolvable transaction.
	PreflightTwoPhaseCommit(ctx context.Context) error
}

// TwoPhaseCommit is an optional interface for sinks that support 2PC.
//
// It is driven by pkg/engine/twopc.Coordinator, which a transactional sink
// group (pkg/comm/sink/txgroup) uses to commit several sinks atomically. The
// coordinator makes its decision durable before telling any participant, so a
// crash mid-round is resolved on the next start rather than left in doubt.
//
// Implement this only with genuine prepared-transaction semantics. A no-op
// implementation is actively harmful: the contract reports failure through the
// error return, so a Rollback that returns nil without rolling anything back
// tells a future coordinator the abort succeeded while the writes stand.
type TwoPhaseCommit interface {
	Transactional
	// Prepare votes to commit, under a transaction ID the coordinator supplies.
	//
	// The ID is an argument rather than a return value because of what happens
	// when the process dies mid-flight. A participant that named its own
	// transaction left a window between Prepare returning and the coordinator
	// writing that name down: a crash there leaves a prepared transaction
	// nothing can name, and on PostgreSQL a prepared transaction holds its
	// locks cluster-wide until somebody finds it by hand in
	// pg_prepared_xacts. Supplying the ID lets the coordinator record it
	// *before* the transaction exists, so recovery can always name what it
	// might have created.
	//
	// The returned string is the ID actually in force. It is normally the one
	// passed in; a participant that cannot honour 2PC in its current
	// configuration may return its own sentinel instead — the PostgreSQL sink
	// does this behind a transaction pooler, where PREPARE TRANSACTION is
	// unavailable and it degrades to a local commit.
	Prepare(ctx context.Context, txID string) (string, error)
	CommitPrepared(ctx context.Context, txID string) error
	RollbackPrepared(ctx context.Context, txID string) error
}

// NamedBegin is an optional interface for a TwoPhaseCommit participant that has
// to name its transaction when it opens it rather than when it prepares it.
//
// MySQL XA is the case: XA START takes the identifier, and an XA transaction
// cannot be renamed afterwards. Without this the participant would have to
// invent a name at Begin and report it back from Prepare, and a crash between
// that Prepare returning and the coordinator recording the substitute would
// leave a prepared transaction nothing can name — the window the
// coordinator-supplied ID in Prepare exists to close.
//
// The coordinator calls BeginNamed instead of Begin when a participant has it,
// and later calls Prepare with the same txID. An open transaction that has not
// been prepared is not in doubt — a crash rolls it back — so the name does not
// need to be durable yet; it is recorded before Prepare, as for every
// participant.
type NamedBegin interface {
	BeginNamed(ctx context.Context, txID string) error
}

// Formatter defines the interface for formatting messages before they are written to a sink.
type Formatter interface {
	Format(msg Message) ([]byte, error)
}

// Logger defines the interface for logging in Hermod.
type Logger interface {
	Debug(msg string, keysAndValues ...any)
	Info(msg string, keysAndValues ...any)
	Warn(msg string, keysAndValues ...any)
	Error(msg string, keysAndValues ...any)
}

// VHostScoped is implemented by a message that knows which vhost's workflow it
// is running in. The engine sets it when the message is read; it is not part of
// the message's data or metadata, so a payload cannot set it. secret() uses it
// to answer from that vhost's own secrets.
type VHostScoped interface {
	VHost() string
	SetVHost(vhost string)
}

// Loggable defines an optional interface for things that support structured logging.
type Loggable interface {
	SetLogger(Logger)
}

// StateStore defines an interface for persistent key-value storage used by transformers.
type StateStore interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Set(ctx context.Context, key string, value []byte) error
	Delete(ctx context.Context, key string) error
}

// TraceStep represents a single step in a message's journey.
type TraceStep struct {
	NodeID    string         `json:"node_id"`
	Timestamp time.Time      `json:"timestamp" omitzero:"true"`
	Duration  time.Duration  `json:"duration" omitzero:"true"`
	Before    map[string]any `json:"before,omitempty" omitzero:"true"`
	After     map[string]any `json:"after,omitempty" omitzero:"true"`
	Error     string         `json:"error,omitempty"`
	Lineage   string         `json:"lineage,omitempty"`
	// Wait is how long the step waited for room on its database or API, and
	// behind whom; nil when it did not wait.
	Wait *StepWait `json:"wait,omitempty"`
	// Diagnosis is what Hermod found about why the step failed, laid out;
	// nil when its error carried none (see Diagnosed).
	Diagnosis *Diagnosis `json:"diagnosis,omitempty"`
	// Pictures are what a step that works on a screen saw, oldest first. They
	// are kept beside the payload, never in it, so they do not travel on with
	// the message.
	Pictures []Picture `json:"pictures,omitempty"`
}

// TraceRecorder defines the interface for recording message traces.
type TraceRecorder interface {
	RecordStep(ctx context.Context, workflowID, messageID string, step TraceStep)
}

// OutboxItem represents a message persisted for reliable delivery.
type OutboxItem struct {
	ID         string            `json:"id"`
	WorkflowID string            `json:"workflow_id"`
	SinkID     string            `json:"sink_id"`
	Payload    []byte            `json:"payload" omitzero:"true"`
	Metadata   map[string]string `json:"metadata" omitzero:"true"`
	CreatedAt  time.Time         `json:"created_at" omitzero:"true"`
	Attempts   int               `json:"attempts"`
	LastError  string            `json:"last_error,omitempty"`
	Status     string            `json:"status"` // pending, processing, failed
}

// OutboxStorage defines the interface for persisting and retrieving outbox items.
type OutboxStorage interface {
	CreateOutboxItem(ctx context.Context, item OutboxItem) error
	ListOutboxItems(ctx context.Context, status string, limit int) ([]OutboxItem, error)
	DeleteOutboxItem(ctx context.Context, id string) error
	UpdateOutboxItem(ctx context.Context, item OutboxItem) error
}

type contextKey string

const (
	StateStoreKey        contextKey = "stateStore"
	RegistryKey          contextKey = "registry"
	WorkflowIDKey        contextKey = "workflow_id"
	NodeIDKey            contextKey = "node_id"
	LastTraceSnapshotKey contextKey = "lastTraceSnapshot"
	// StepWorkflowKey is the workflow a step runs for, set on every
	// transformation. It is for naming the step -- what Hermod is running on a
	// database, and who holds it -- and nothing keys state by it.
	// WorkflowIDKey is kept apart because transformers that key their state by
	// it (rolling, aggregate, sampling) must not have that state moved.
	StepWorkflowKey contextKey = "step_workflow_id"
)

// Handler is a function type for processing received messages.
type Handler func(ctx context.Context, msg Message) error

// MetaOrderingKey names the row a message changes.
//
// It is the unit of ordering: two messages carrying the same key are delivered
// in the order the source produced them, and messages carrying different keys
// are free to run in parallel. The engine pins a key to one worker and one sink
// shard, so the guarantee holds end to end rather than only inside the writer.
//
// It must identify a *row*, not a change. A CDC message's ID is its LSN, which
// is unique per change — hashing on that scatters every change to one row across
// every worker, which is the opposite of what is wanted. Sources that know their
// row identity set this to schema.table plus the primary-key values; the format
// is opaque, only equality matters.
//
// Empty means "no order to keep" — a queue message, a cron tick, a batch row —
// and those are spread across workers exactly as before.
const MetaOrderingKey = "_hermod_order_key"

// MetaSinkNode names the sink node a routed message reached.
//
// A workflow draws each destination as its own sink node, and several of them
// may share one engine sink: the members of a transaction that commit together
// are one sink to the engine, so that one writer hands them a batch and runs
// two-phase commit across them. Inside that sink the rows are no longer alike —
// one branch of the workflow built a row for one database and another branch a
// row for another — and this is what tells them apart. The traversal sets it on
// every message it routes; a sink that has no use for it ignores it.
const MetaSinkNode = "_hermod_sink_node"

// OrderingKey returns the message's ordering key, or "" when it has none.
//
// It must not clone the metadata map to read one entry. This runs once per
// message on the dispatch path, and cloning there cost about a third of the
// engine's throughput (165k -> 108k msgs/s measured) for a single map lookup.
//
// It used to avoid the clone by indexing MetadataRef's live map with no lock
// held, on the ground that the caller owns the message — taken off the buffer,
// not yet handed to a worker. That held for the dispatch path it was written for
// and not for the caller it later acquired: sinkWriter.pickShard calls this from
// the per-sink enqueue goroutines runner.go fans out with swg.Go, one per target
// and all holding the same message, while the sinks' workers write delivery
// markers and trace lineage back onto it through the locked SetMetadata. An
// unlocked read against a locked write is a race, and the runtime makes a racing
// map read fatal.
//
// MetadataValue takes the read lock and still does not clone, so there is no
// longer a cost to trade against correctness here.
func OrderingKey(msg Message) string {
	v, _ := MetadataValue(msg, MetaOrderingKey)
	return v
}

// BuildOrderingKey composes an ordering key from a table and its key values.
// It returns "" when there are no key values, because a row that cannot be
// identified cannot be ordered against itself.
func BuildOrderingKey(schema, table string, keyValues []string) string {
	if len(keyValues) == 0 || table == "" {
		return ""
	}
	var b strings.Builder
	if schema != "" {
		b.WriteString(schema)
		b.WriteByte('.')
	}
	b.WriteString(table)
	b.WriteByte(':')
	for i, v := range keyValues {
		if i > 0 {
			b.WriteByte('|')
		}
		b.WriteString(v)
	}
	return b.String()
}
