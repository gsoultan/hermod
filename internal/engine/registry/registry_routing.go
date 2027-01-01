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
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/engine/registry/interfaces"
	"github.com/gsoultan/hermod/internal/engine/registry/noderetry"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
	"github.com/gsoultan/hermod/pkg/infra/tracing"
	"go.opentelemetry.io/otel/attribute"
)

// --- Multi-Source ---

type subSource struct {
	nodeID   string
	sourceID string
	source   hermod.Source
	running  bool

	// failures counts consecutive read failures and retryAt is when this
	// sub-source may next be respawned. A reader goroutine exits on error and is
	// respawned lazily by the next multiSource.Read; without a backoff that
	// makes a permanently dead source retry once per Read — measured at ~60k
	// attempts/second — which burns a core for as long as the workflow runs.
	// Both fields are guarded by multiSource.mu.
	failures int
	retryAt  time.Time
}

// subSourceRetryBase and subSourceRetryMax bound the per-source backoff. The
// floor keeps a briefly-flapping source rejoining quickly; the ceiling keeps a
// long-dead one cheap. This is deliberately separate from the engine-wide
// reconnect backoff in runner.go: that one pauses the whole workflow, while
// this one only holds back the source that is actually failing.
const (
	subSourceRetryBase = 100 * time.Millisecond
	subSourceRetryMax  = 5 * time.Second
)

// retryDelay returns the backoff for the current consecutive-failure count,
// doubling from the base up to the cap.
func retryDelay(failures int) time.Duration {
	if failures < 1 {
		return subSourceRetryBase
	}
	d := subSourceRetryBase
	for range failures - 1 {
		d *= 2
		if d >= subSourceRetryMax {
			return subSourceRetryMax
		}
	}
	return d
}

// readSubSource reads one message from source, turning a panic in its Read
// into a read error. Each sub-source is read on a goroutine of its own, outside
// the engine's recover, so a connector bug used to end the whole process; as an
// error it backs this one source off and leaves its siblings and every other
// workflow running.
func readSubSource(ctx context.Context, source hermod.Source) (msg hermod.Message, err error) {
	defer func() {
		if p := recover(); p != nil {
			msg, err = nil, fmt.Errorf("source read panicked: %v", p)
		}
	}()
	return source.Read(ctx)
}

type multiSource struct {
	sources []*subSource
	msgChan chan hermod.Message
	errChan chan error
	mu      sync.Mutex
	closed  bool

	// workflowID labels the per-source backoff metric. It is set at build time
	// and never mutated, so it needs no lock.
	workflowID string
}

func (m *multiSource) Read(ctx context.Context) (hermod.Message, error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, errors.New("multiSource closed")
	}

	now := time.Now()
	// If every source ends up backing off, nothing will produce and nothing will
	// wake this call: the select below would block until the workflow is
	// cancelled. Track when the earliest one becomes eligible so the wait can be
	// bounded by that instead.
	anyRunning := false
	var nextRetry time.Time
	for _, s := range m.sources {
		if !s.running && !now.Before(s.retryAt) {
			s.running = true
			go func(ss *subSource) {
				defer func() {
					m.mu.Lock()
					ss.running = false
					m.mu.Unlock()
				}()
				for {
					// A source is allowed to return (nil, nil) meaning "nothing
					// right now" — runner.go handles exactly that. The loop below
					// only returns on a read error, or when *sending a message*
					// loses the race to ctx.Done(); a source that keeps yielding
					// nothing hits neither, so this goroutine outlived every
					// cancellation and spun for the life of the process. That is
					// one leaked, CPU-burning goroutine per source per workflow
					// stop, which is what a restart loop accumulates.
					if ctx.Err() != nil {
						return
					}
					msg, err := readSubSource(ctx, ss.source)
					if err != nil {
						// Hold this source back before it is respawned. Only the
						// failing source is delayed; its healthy peers keep
						// streaming through the same multiplexer.
						m.mu.Lock()
						ss.failures++
						ss.retryAt = time.Now().Add(retryDelay(ss.failures))
						m.mu.Unlock()
						// A source stuck in backoff delivers nothing while the
						// workflow still reports healthy, because its siblings
						// are fine. Without this counter that is invisible.
						telemetry.SubSourceBackoff.WithLabelValues(m.workflowID, ss.sourceID).Inc()
						// Which source lost changes is what resolving the gap edits.
						var gap *hermod.ChangesMissing
						if errors.As(err, &gap) && gap.SourceID == "" {
							gap.SourceID = ss.sourceID
						}
						if ctx.Err() == nil {
							select {
							case m.errChan <- err:
							case <-ctx.Done():
							}
						}
						return
					}
					if msg != nil {
						// A successful read clears the backoff, so a source that
						// flaps once is not penalised for the rest of its life.
						m.mu.Lock()
						ss.failures = 0
						ss.retryAt = time.Time{}
						m.mu.Unlock()
						msg.SetMetadata("_source_node_id", ss.nodeID)

						// Where a trace begins for the workflow path. Started and
						// ended around the handover rather than around the Read
						// above, which blocks until something arrives — a quiet
						// source would otherwise report its idle time as work. The
						// context cannot be passed on, because the nodes that
						// process this message run on other goroutines, so it
						// travels on the message and is picked up in
						// RunWorkflowNode.
						// Attributes deferred: tracing.Inject below depends
						// on the span context, not on them, so a non-recording
						// span still stamps the message exactly as before.
						readCtx, span := tracing.StartSpan(ctx, tracer, "source.receive")
						if span.IsRecording() {
							span.SetAttributes(
								attribute.String("workflow_id", m.workflowID),
								attribute.String("source_id", ss.sourceID),
								attribute.String("node_id", ss.nodeID),
								attribute.String("message_id", msg.ID()),
								attribute.String("table", msg.Table()),
							)
						}
						tracing.Inject(readCtx, msg)
						span.End()

						select {
						case m.msgChan <- msg:
						case <-ctx.Done():
							return
						}
					}
				}
			}(s)
		}
		if s.running {
			anyRunning = true
		} else if nextRetry.IsZero() || s.retryAt.Before(nextRetry) {
			nextRetry = s.retryAt
		}
	}
	m.mu.Unlock()

	if !anyRunning && !nextRetry.IsZero() {
		wait := max(time.Until(nextRetry), 0)
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case err := <-m.errChan:
			return nil, err
		case msg := <-m.msgChan:
			return msg, nil
		case <-timer.C:
			// A source is eligible again. Return the sentinel so the engine's
			// read loop calls back in and respawns it, rather than reporting a
			// failure that has not happened.
			return nil, nil
		}
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case err := <-m.errChan:
		return nil, err
	case msg := <-m.msgChan:
		return msg, nil
	}
}

func (m *multiSource) Ack(ctx context.Context, msg hermod.Message) error {
	nodeID, _ := hermod.MetadataValue(msg, "_source_node_id")
	for _, s := range m.sources {
		if s.nodeID == nodeID {
			return s.source.Ack(ctx, msg)
		}
	}
	return nil
}

// RunFinished passes on how a run ended to the source node that read it, when
// that source wants to know (hermod.RunFinisher).
func (m *multiSource) RunFinished(msg hermod.Message, ok bool) bool {
	nodeID, _ := hermod.MetadataValue(msg, "_source_node_id")
	for _, s := range m.sources {
		if s.nodeID != nodeID {
			continue
		}
		if f, isFinisher := s.source.(hermod.RunFinisher); isFinisher {
			return f.RunFinished(msg, ok)
		}
		return false
	}
	return false
}

func (m *multiSource) GetState() map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()

	combined := make(map[string]string)
	for _, s := range m.sources {
		if st, ok := s.source.(hermod.Stateful); ok {
			state := st.GetState()
			for k, v := range state {
				combined[s.nodeID+":"+k] = v
			}
		}
	}
	return combined
}

func (m *multiSource) SetState(state map[string]string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	perSource := make(map[string]map[string]string)
	for key, val := range state {
		for _, s := range m.sources {
			prefix := s.nodeID + ":"
			if len(key) > len(prefix) && key[:len(prefix)] == prefix {
				realKey := key[len(prefix):]
				if perSource[s.nodeID] == nil {
					perSource[s.nodeID] = make(map[string]string)
				}
				perSource[s.nodeID][realKey] = val
			}
		}
	}
	for _, s := range m.sources {
		if st, ok := s.source.(hermod.Stateful); ok {
			if ps, found := perSource[s.nodeID]; found {
				st.SetState(ps)
			}
		}
	}
}

func (m *multiSource) Ping(ctx context.Context) error {
	for _, s := range m.sources {
		if err := s.source.Ping(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (m *multiSource) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.closed {
		return nil
	}
	m.closed = true
	var lastErr error
	for _, s := range m.sources {
		if err := s.source.Close(); err != nil {
			lastErr = err
		}
	}
	return lastErr
}

// --- Stateful Source Wrapper ---

type statefulSource struct {
	hermod.Source
	registry *Registry
	sourceID string

	// saved is the state last written, so an acknowledgement that leaves the
	// state as it was costs no storage write.
	savedMu sync.Mutex
	saved   map[string]string
}

// saveState writes state unless it is what was written last.
func (s *statefulSource) saveState(ctx context.Context, state map[string]string) error {
	s.savedMu.Lock()
	defer s.savedMu.Unlock()
	if s.saved != nil && maps.Equal(s.saved, state) {
		return nil
	}
	if err := s.registry.storage.UpdateSourceState(ctx, s.sourceID, state); err != nil {
		return err
	}
	s.saved = maps.Clone(state)
	return nil
}

func (s *statefulSource) Ack(ctx context.Context, msg hermod.Message) error {
	if err := s.Source.Ack(ctx, msg); err != nil {
		return err
	}
	if st, ok := s.Source.(hermod.Stateful); ok {
		state := st.GetState()
		if len(state) > 0 && s.registry != nil && s.registry.storage != nil {
			if err := s.saveState(ctx, state); err != nil {
				return fmt.Errorf("failed to persist source state for %s: %w", s.sourceID, err)
			}
		}
	}
	return nil
}

// RunFinished passes on how a run ended, and saves the state at once: a run
// that succeeded is what moves a cron source's "last successful run", and
// saved only on the next Ack it would come back one run behind after a
// restart.
func (s *statefulSource) RunFinished(msg hermod.Message, ok bool) bool {
	f, isFinisher := s.Source.(hermod.RunFinisher)
	if !isFinisher || !f.RunFinished(msg, ok) {
		// Only a source that acted on it has state to save now. A polling
		// source's cursor is saved by its own checkpoints, which wait for
		// acknowledgements; saving it here, after one message, would store it
		// early and add a storage write to every message.
		return false
	}
	st, stateful := s.Source.(hermod.Stateful)
	if !stateful || s.registry == nil || s.registry.storage == nil {
		return true
	}
	state := st.GetState()
	if len(state) == 0 {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), runStateSaveTimeout)
	defer cancel()
	if err := s.saveState(ctx, state); err != nil && s.registry.logger != nil {
		s.registry.logger.Error("Failed to persist source state after a run", "source_id", s.sourceID, "error", err)
	}
	return true
}

// runStateSaveTimeout bounds saving a source's state after a run.
const runStateSaveTimeout = 10 * time.Second

func (s *statefulSource) GetState() map[string]string {
	if st, ok := s.Source.(hermod.Stateful); ok {
		return st.GetState()
	}
	return nil
}

func (s *statefulSource) SetState(state map[string]string) {
	if st, ok := s.Source.(hermod.Stateful); ok {
		st.SetState(state)
	}
}

func (s *statefulSource) DiscoverDatabases(ctx context.Context) ([]string, error) {
	if d, ok := s.Source.(hermod.Discoverer); ok {
		return d.DiscoverDatabases(ctx)
	}
	return nil, errors.New("source does not support database discovery")
}

func (s *statefulSource) DiscoverTables(ctx context.Context) ([]string, error) {
	if d, ok := s.Source.(hermod.Discoverer); ok {
		return d.DiscoverTables(ctx)
	}
	return nil, errors.New("source does not support table discovery")
}

func (s *statefulSource) DiscoverColumns(ctx context.Context, table string) ([]hermod.ColumnInfo, error) {
	if d, ok := s.Source.(hermod.ColumnDiscoverer); ok {
		return d.DiscoverColumns(ctx, table)
	}
	return nil, errors.New("source does not support column discovery")
}

func (s *statefulSource) Sample(ctx context.Context, table string) (hermod.Message, error) {
	if d, ok := s.Source.(hermod.Sampler); ok {
		return d.Sample(ctx, table)
	}
	return nil, errors.New("source does not support sampling")
}

func (s *statefulSource) Snapshot(ctx context.Context, tables ...string) error {
	if sn, ok := s.Source.(hermod.Snapshottable); ok {
		return sn.Snapshot(ctx, tables...)
	}
	return fmt.Errorf("source %s does not support manual snapshots", s.sourceID)
}

func (s *statefulSource) ExecuteSQL(ctx context.Context, query string) ([]map[string]any, error) {
	if se, ok := s.Source.(hermod.SQLExecutor); ok {
		return se.ExecuteSQL(ctx, query)
	}
	return nil, fmt.Errorf("%w: source does not support SQL execution", hermod.ErrNotSupported)
}

func (s *statefulSource) SetLogger(logger hermod.Logger) {
	if l, ok := s.Source.(hermod.Loggable); ok {
		l.SetLogger(logger)
	}
}

func (s *statefulSource) IsReady(ctx context.Context) error {
	if r, ok := s.Source.(hermod.ReadyChecker); ok {
		return r.IsReady(ctx)
	}
	return s.Ping(ctx)
}

// The forwards below exist because statefulSource embeds the hermod.Source
// interface, and embedding an interface promotes only the methods that
// interface declares. Every optional capability of the wrapped source —
// lag, outstanding work, stream liveness — is therefore invisible through this
// wrapper unless it is forwarded by hand.
//
// This is not hypothetical: GetLag was dropped here, so multiSource.GetLag
// found no LagReporter, and the engine read zero lag for every CDC workflow.
// Workflow status, WAL-retention alerting and the stall watchdog's lag fallback
// were all reading a constant zero. TestSourceWrappersForwardOptionalInterfaces
// exists to fail the moment a wrapper or an interface is added without a
// matching forward.

// GetLag forwards replication lag from the wrapped source.
func (s *statefulSource) GetLag(ctx context.Context) (uint64, error) {
	if lr, ok := s.Source.(hermod.LagReporter); ok {
		return lr.GetLag(ctx)
	}
	return 0, nil
}

// SlotLags forwards which replication slots the wrapped source measured.
func (s *statefulSource) SlotLags() []hermod.SlotLag {
	if sr, ok := s.Source.(hermod.SlotLagReporter); ok {
		return sr.SlotLags()
	}
	return nil
}

// PendingWork forwards the wrapped source's outstanding-work signal.
func (s *statefulSource) PendingWork() (pending bool, known bool) {
	if pw, ok := s.Source.(hermod.PendingWorkReporter); ok {
		return pw.PendingWork()
	}
	return false, false
}

// LastStreamActivity forwards the wrapped source's stream liveness clock.
func (s *statefulSource) LastStreamActivity() time.Time {
	if lr, ok := s.Source.(hermod.StreamLivenessReporter); ok {
		return lr.LastStreamActivity()
	}
	return time.Time{}
}

// StreamSilenceThreshold forwards the wrapped source's silence deadline.
func (s *statefulSource) StreamSilenceThreshold() time.Duration {
	if lr, ok := s.Source.(hermod.StreamLivenessReporter); ok {
		return lr.StreamSilenceThreshold()
	}
	return 0
}

// --- Workflow Node Execution ---

// RunWorkflowNode runs one node on context.Background(). Nothing can cancel
// it, so a running workflow uses RunWorkflowNodeContext instead.
func (r *Registry) RunWorkflowNode(workflowID string, node *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error) {
	return r.runWorkflowNode(context.Background(), workflowID, node, msg)
}

// RunWorkflowNodeContext runs one node bound to ctx. The traversal passes the
// workflow's lifetime context, so stopping or draining a workflow cancels a
// lookup or API call in flight instead of waiting out the node's own timeout.
func (r *Registry) RunWorkflowNodeContext(ctx context.Context, workflowID string, node *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return r.runWorkflowNode(ctx, workflowID, node, msg)
}

// runWorkflowNode is RunWorkflowNode on a root context the caller chooses. A
// running workflow uses its own lifetime context; a simulation adds its overlay
// on the state store and its SQL sandbox to it (see previewContext).
// withRegistry is ctx carrying r under hermod.RegistryKey. A running
// workflow's walk already carries it (withNodeContext), so this allocates only
// for a caller that starts from a bare context, such as a preview.
func (r *Registry) withRegistry(ctx context.Context) context.Context {
	if have, _ := ctx.Value(hermod.RegistryKey).(*Registry); have == r {
		return ctx
	}
	return context.WithValue(ctx, hermod.RegistryKey, r)
}

// withNodeContext is ctx carrying what nodes and transformations look up on
// it: r under hermod.RegistryKey, and r's state store under
// hermod.StateStoreKey unless one is there already. A store already on the
// context wins: a preview puts an overlay there, which reads the live store and
// keeps every write to itself.
func (r *Registry) withNodeContext(ctx context.Context) context.Context {
	ctx = r.withRegistry(ctx)
	if _, scoped := ctx.Value(hermod.StateStoreKey).(hermod.StateStore); !scoped && r.stateStore != nil {
		ctx = context.WithValue(ctx, hermod.StateStoreKey, r.stateStore)
	}
	return ctx
}

func (r *Registry) runWorkflowNode(root context.Context, workflowID string, node *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error) {
	if msg == nil {
		return nil, "", nil
	}

	ctx := r.withRegistry(root)
	// In a preview or a dry run, nodes that use the database take turns on
	// the message's sandbox connection; see sqlutil.EnterNode.
	ctx, leave := sqlutil.EnterNode(ctx)
	defer leave()
	// Background is a fresh root, so without this every node was its own
	// trace and a message passing through five nodes produced five unrelated
	// traces. The link comes off the message because the node runs on a
	// different goroutine from the read that produced it.
	ctx = tracing.Extract(ctx, msg)
	// Attributes are set after the span rather than passed to Start, so they
	// are not built for a span nobody records — which, with no TracerProvider
	// installed, is every span. This runs per node per message, so it was four
	// attribute values, a slice and the option wrapper on the hottest path
	// there is. The sampler does not read attributes (see the note at
	// writeToSink), so the two are equivalent.
	ctx, span := tracing.StartSpan(ctx, tracer, "RunWorkflowNode")
	if span.IsRecording() {
		span.SetAttributes(
			attribute.String("workflow_id", workflowID),
			attribute.String("node_id", node.ID),
			attribute.String("node_type", node.Type),
			attribute.String("message_id", msg.ID()),
		)
	}
	defer span.End()

	// Broadcast live message for observability
	r.broadcastLiveMessageFromHermod(workflowID, node.ID, msg, false, "")

	execute := func() ([]hermod.Message, string, error) {
		if executor, ok := interfaces.GetNodeExecutor(node.Type); ok {
			// Per attempt, so a retry reads a rotated secret.
			run, err := r.withExpandedConfig(ctx, node, msg)
			if err != nil {
				return nil, "", err
			}
			return executor.Execute(ctx, r, workflowID, run, msg)
		}
		// Default/Fallback behavior (merging, sink, source, etc.)
		return []hermod.Message{msg}, "", nil
	}
	msgs, branch, err := waitOutBusyStep(ctx, node.ID, msg, execute)
	if err != nil && noderetry.Configured(node.Config) {
		msgs, branch, err = r.retryNode(ctx, workflowID, node, msg, msgs, branch, err, execute)
	}

	// Ensure all messages returned are owned by the caller (they should each have
	// exactly one reference for the caller to manage). If we are returning the
	// input message (which is owned by our caller), we must increment its
	// reference count so that our caller can safely release the result later
	// without impacting the input's original reference count.
	for _, m := range msgs {
		if m == msg {
			m.Retain()
		}
	}
	inheritVHost(msg, msgs)

	return msgs, branch, err
}

// waitOutBusyStep runs a node, and when it answers busy -- its database or API
// is up and has no room right now -- has the engine running the workflow wait
// it out, so heavy traffic makes the step slower rather than failing the
// message. Only a busy answer is repeated, and a step only answers busy when
// nothing was done (see hermod.ErrBusy), so repeating it is safe. Ordinary
// errors go on to the node's retry policy as before.
//
// With no waiter in the context -- a preview, a test run -- the busy answer is
// returned as it is.
func waitOutBusyStep(ctx context.Context, nodeID string, in hermod.Message,
	execute func() ([]hermod.Message, string, error),
) ([]hermod.Message, string, error) {
	msgs, branch, err := execute()
	if !errors.Is(err, hermod.ErrBusy) {
		return msgs, branch, err
	}
	w, ok := hermod.BusyWaiterFrom(ctx)
	if !ok {
		return msgs, branch, err
	}
	first, last := true, err
	began := time.Now()
	defer func(firstBusy error) { hermod.AddStepWait(ctx, time.Since(began), firstBusy) }(err)
	err = w.WaitOutBusy(ctx, "step:"+nodeID, func() error {
		if first {
			first = false
			return last
		}
		releaseAttempt(msgs, in)
		msgs, branch, last = execute()
		return last
	})
	if errors.Is(last, hermod.ErrBusy) {
		// The wait ended before the step had room (a stop, a drain): the last
		// attempt's answer is not what the step returns.
		releaseAttempt(msgs, in)
		return nil, "", err
	}
	return msgs, branch, err
}

// releaseAttempt releases the messages a discarded attempt produced. The input
// is not: runWorkflowNode retains it for the caller only when it is returned,
// which a discarded attempt never is.
func releaseAttempt(msgs []hermod.Message, in hermod.Message) {
	for _, m := range msgs {
		if m != nil && m != in {
			m.Release()
		}
	}
}

// retryNode applies a node's retry policy after its first attempt failed.
//
// It runs inside the node's execution, so everything around it sees one
// outcome per message: the trace step, the per-node telemetry, the circuit
// breaker count and the dead-lettering in the traversal all happen once, after
// the last attempt. A policy that does not parse leaves the first failure as it
// is; workflow validation reports the policy before the workflow is saved.
func (r *Registry) retryNode(ctx context.Context, workflowID string, node *storage.WorkflowNode, msg hermod.Message,
	firstMsgs []hermod.Message, firstBranch string, firstErr error,
	execute func() ([]hermod.Message, string, error),
) ([]hermod.Message, string, error) {
	policy, perr := noderetry.Parse(node.Config)
	if perr != nil || policy.MaxAttempts <= 1 {
		return firstMsgs, firstBranch, firstErr
	}

	type attempt struct {
		msgs   []hermod.Message
		branch string
	}
	first := true
	res, err := noderetry.Run(ctx, policy,
		func() (attempt, error) {
			if first {
				first = false
				return attempt{firstMsgs, firstBranch}, firstErr
			}
			m, b, e := execute()
			return attempt{m, b}, e
		},
		// A failed attempt's own messages are released before the next one.
		// The input is not: runWorkflowNode retains it for the caller only
		// when it is returned, which a discarded attempt never is.
		func(a attempt) {
			for _, m := range a.msgs {
				if m != nil && m != msg {
					m.Release()
				}
			}
		},
		func(n int, wait time.Duration, cause error) {
			r.broadcastLog(workflowID, "WARN", fmt.Sprintf("Node %s failed (attempt %d of %d), retrying in %s: %v",
				r.getNodeName(*node), n, policy.MaxAttempts, wait, cause))
		},
	)
	return res.msgs, res.branch, err
}

// inheritVHost marks the messages a node produced with the vhost of the
// message it was given. A node that builds new messages -- a fan-out, a
// lookup that replaces the record -- hands them on in the same workflow, and
// secret() further down has to keep answering for that workflow's vhost.
func inheritVHost(from hermod.Message, to []hermod.Message) {
	src, ok := from.(hermod.VHostScoped)
	if !ok {
		return
	}
	vhost := src.VHost()
	if vhost == "" {
		return
	}
	for _, m := range to {
		if m == nil || m == from {
			continue
		}
		if dst, ok := m.(hermod.VHostScoped); ok && dst.VHost() == "" {
			dst.SetVHost(vhost)
		}
	}
}

// --- Helper Functions ---

func getValByPath(data map[string]any, path string) any {
	return evaluator.GetValByPath(data, path)
}

func setValByPath(data map[string]any, path string, val any) {
	evaluator.SetValByPath(data, path, val)
}

func (r *Registry) evaluateConditions(msg hermod.Message, conditions []map[string]any) bool {
	return evaluator.EvaluateConditions(msg, conditions)
}

func (r *Registry) evaluateAdvancedExpression(msg hermod.Message, expr any) any {
	return r.evaluator.EvaluateAdvancedExpression(msg, expr)
}

func findNodeByID(nodes []storage.WorkflowNode, id string) *storage.WorkflowNode {
	for i := range nodes {
		if nodes[i].ID == id {
			return &nodes[i]
		}
	}
	return nil
}

// GetLag reports the largest lag among the sources feeding this workflow.
//
// A workflow can read from several sources; it is behind by as much as its
// worst one. Without this the multiplexer hid every source's lag from the
// engine, so status, retention alerting and stall detection all saw zero.
func (m *multiSource) GetLag(ctx context.Context) (uint64, error) {
	var worst uint64
	for _, s := range m.sources {
		if s == nil || s.source == nil {
			continue
		}
		lr, ok := s.source.(hermod.LagReporter)
		if !ok {
			continue
		}
		if lag, err := lr.GetLag(ctx); err == nil && lag > worst {
			worst = lag
		}
	}
	return worst, nil
}

// SlotLags lists the replication slots of every source feeding this workflow.
func (m *multiSource) SlotLags() []hermod.SlotLag {
	var out []hermod.SlotLag
	for _, s := range m.sources {
		if s == nil || s.source == nil {
			continue
		}
		if sr, ok := s.source.(hermod.SlotLagReporter); ok {
			out = append(out, sr.SlotLags()...)
		}
	}
	return out
}

// PendingWork reports whether any source feeding this workflow is still owed
// acknowledgements. known is false only when no source can answer at all, so a
// multiplexer over sources that cannot tell leaves the engine on its own
// fallback rather than asserting that nothing is outstanding.
func (m *multiSource) PendingWork() (pending bool, known bool) {
	for _, s := range m.sources {
		if s == nil || s.source == nil {
			continue
		}
		pw, ok := s.source.(hermod.PendingWorkReporter)
		if !ok {
			continue
		}
		srcPending, srcKnown := pw.PendingWork()
		if !srcKnown {
			continue
		}
		known = true
		if srcPending {
			return true, true
		}
	}
	return false, known
}

// LastStreamActivity reports the least recent activity across the sources that
// hold a server-pushed stream, so the quietest stream is the one judged.
//
// Sources without a stream (a polling SQL source, say) report the zero time and
// are skipped: they have no cadence to be measured against, and including them
// would make every mixed workflow look permanently wedged.
func (m *multiSource) LastStreamActivity() time.Time {
	var oldest time.Time
	for _, s := range m.sources {
		if s == nil || s.source == nil {
			continue
		}
		lr, ok := s.source.(hermod.StreamLivenessReporter)
		if !ok || lr.StreamSilenceThreshold() <= 0 {
			continue
		}
		last := lr.LastStreamActivity()
		if last.IsZero() {
			continue
		}
		if oldest.IsZero() || last.Before(oldest) {
			oldest = last
		}
	}
	return oldest
}

// StreamSilenceThreshold reports the most generous deadline among the sources
// that hold a stream.
//
// Pairing the least recent activity with the largest threshold is deliberately
// conservative: with sources on servers configured differently, this can be slow
// to notice one of them going quiet, but it can never declare a healthy stream
// dead. Under-reporting is recoverable — the progress watchdog is still
// watching — while a spurious restart of a working pipeline is not.
func (m *multiSource) StreamSilenceThreshold() time.Duration {
	var widest time.Duration
	for _, s := range m.sources {
		if s == nil || s.source == nil {
			continue
		}
		lr, ok := s.source.(hermod.StreamLivenessReporter)
		if !ok {
			continue
		}
		if th := lr.StreamSilenceThreshold(); th > widest {
			widest = th
		}
	}
	return widest
}
