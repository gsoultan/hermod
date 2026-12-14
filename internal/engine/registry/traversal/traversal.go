// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package traversal

import (
	"context"
	"fmt"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
	pkgengine "github.com/gsoultan/hermod/pkg/engine"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
)

type Registry interface {
	// RunWorkflowNodeContext runs a node bound to ctx, the workflow's lifetime
	// context, so stopping the workflow cancels the node's in-flight calls.
	RunWorkflowNodeContext(ctx context.Context, workflowID string, node *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error)
	IsDebuggerAttached(workflowID string) bool
	// PauseForDebuggerContext returns when ctx ends as well as when the
	// debugger answers.
	PauseForDebuggerContext(ctx context.Context, workflowID string, nodeID string, msg hermod.Message)
	// BreakpointsWatched reports whether anyone is attached to answer the
	// workflow's edge breakpoints.
	BreakpointsWatched(workflowID string) bool
	// PauseAtEdge holds msg on an edge breakpoint until the debugger answers or
	// ctx ends.
	PauseAtEdge(ctx context.Context, workflowID, edgeID, targetNodeID string, msg hermod.Message)
	BroadcastLog(workflowID, level, message, details string)
	Logger() hermod.Logger
	// RecordCircuitBreakerFailure counts a downstream failure against a breaker.
	RecordCircuitBreakerFailure(workflowID, breakerNodeID string)
}

type WorkflowTraversal struct {
	Registry   Registry
	Eng        *pkgengine.Engine
	WorkflowID string
	NodeMap    map[string]*storage.WorkflowNode
	Adj        map[string][]string
	NodeIndex  map[string]int
	// EdgeLabels holds, for each source:target pair, the label of every edge
	// between the two in the order the workflow lists them — one entry per
	// edge, "" for an unlabelled one. A pair can carry several edges: two
	// switch cases that do the same thing are drawn into the same node.
	EdgeLabels map[string][]string
	// EdgeBreakpoints holds, by canvas edge ID, the edges a message stops on
	// while a debugger is attached.
	EdgeBreakpoints map[string]bool
	// EdgeIDs holds each edge's canvas ID at its target's position in Adj. nil
	// leaves edges unnamed, so no breakpoint can match.
	EdgeIDs         map[string][]string
	InDegree        map[string]int
	SinkNodeToIndex map[string]int

	// Array-based state for ultra-fast traversal
	CurrentMessages []hermod.Message
	MsgMu           sync.Mutex
	ReceivedCount   []int32
	ResolvedCount   []int32
	Fired           []int32 // 0=not fired, 1=fired

	Routed   []pkgengine.RoutedMessage
	RoutedMu sync.Mutex
	Wg       sync.WaitGroup

	// Run records this message's run for the canvas: each step's state and
	// time, the lines crossed and the steps a branch left out. nil, the usual
	// case, records nothing and costs one nil check per step.
	Run *telemetry.RunRecorder

	// InlineDelivered records that at least one sink node wrote this message
	// itself. Such a node routes nothing on purpose, so without this the engine
	// cannot tell a delivered message from an undeliverable one and refuses to
	// acknowledge data it has in fact written.
	//
	// InlineFailed records that one did not. With several inline sinks, one
	// succeeding does not make the message safe to acknowledge: the failed sink
	// still needs the redelivery that leaving it unacknowledged buys. Only
	// delivered-and-nothing-failed is an acknowledgement.
	InlineDelivered atomic.Bool
	InlineFailed    atomic.Bool

	// DeadLettered records that a failing node parked this message in the
	// dead-letter sink. A failure past a fan-out is parked as a *clone*, so the
	// marker the engine sets on the message it parked never reaches the original
	// the engine is about to make an acknowledge-or-keep decision about. Carrying
	// it on the traversal instead survives the clone, and the router stamps the
	// original once the walk is done.
	DeadLettered atomic.Bool

	// Filtered records that the workflow let this message go no further on
	// purpose: a filter, validator or deduplicate node emitted nothing, or a
	// node's result matched none of the edges leading out of it.
	//
	// Unaccounted records that a walk ended without delivering for any other
	// reason: a node failed, a sink node could not be resolved, or a node that
	// is not a filter emitted nothing. One of these anywhere in the traversal
	// outweighs every deliberate drop in it.
	//
	// The engine sees a filtered message and an undeliverable one as the same
	// thing — a workflow with sinks that routed to none of them — and refuses
	// to acknowledge either. Together these tell them apart; see MetaFiltered.
	Filtered    atomic.Bool
	Unaccounted atomic.Bool

	// Interrupted records that the workflow stopping cut a node off: it could
	// not start, or it failed because the workflow's context ended. Other
	// branches may still have routed the message, and writing those and
	// acknowledging the source loses the branch that was cut off. The router
	// refuses the whole walk instead (pkgengine.ErrWalkInterrupted), so the
	// source redelivers the message on the next run.
	Interrupted atomic.Bool

	// Telemetry receives per-node and per-edge counts for a live workflow. It
	// is built once per workflow (NewTelemetry) and shared by every traversal
	// of it; nil records nothing, which is what a simulation wants.
	Telemetry *Telemetry
}

var TraversalPool = sync.Pool{
	New: func() any {
		return &WorkflowTraversal{}
	},
}

func Acquire(
	reg Registry,
	eng *pkgengine.Engine,
	workflowID string,
	nodeMap map[string]*storage.WorkflowNode,
	adj map[string][]string,
	nodeIndex map[string]int,
	edgeLabels map[string][]string,
	edgeBreakpoints map[string]bool,
	inDegree map[string]int,
	sinkNodeToIndex map[string]int,
) *WorkflowTraversal {
	t := TraversalPool.Get().(*WorkflowTraversal)
	t.Registry = reg
	t.Eng = eng
	t.WorkflowID = workflowID
	t.NodeMap = nodeMap
	t.Adj = adj
	t.NodeIndex = nodeIndex
	t.EdgeLabels = edgeLabels
	t.EdgeBreakpoints = edgeBreakpoints
	t.InDegree = inDegree
	t.SinkNodeToIndex = sinkNodeToIndex

	// Re-initialize slices for the specific workflow topology
	numNodes := len(nodeMap)
	if cap(t.CurrentMessages) < numNodes {
		t.CurrentMessages = make([]hermod.Message, numNodes)
		t.ReceivedCount = make([]int32, numNodes)
		t.ResolvedCount = make([]int32, numNodes)
		t.Fired = make([]int32, numNodes)
	} else {
		t.CurrentMessages = t.CurrentMessages[:numNodes]
		t.ReceivedCount = t.ReceivedCount[:numNodes]
		t.ResolvedCount = t.ResolvedCount[:numNodes]
		t.Fired = t.Fired[:numNodes]
		for i := range t.CurrentMessages {
			t.CurrentMessages[i] = nil
			t.ReceivedCount[i] = 0
			t.ResolvedCount[i] = 0
			t.Fired[i] = 0
		}
	}

	for id, count := range inDegree {
		t.ReceivedCount[nodeIndex[id]] = int32(count)
	}

	t.Routed = t.Routed[:0]
	t.InlineDelivered.Store(false)
	t.InlineFailed.Store(false)
	t.DeadLettered.Store(false)
	t.Filtered.Store(false)
	t.Unaccounted.Store(false)
	t.Interrupted.Store(false)
	return t
}

func Release(t *WorkflowTraversal) {
	t.MsgMu.Lock()
	for i := range t.CurrentMessages {
		if t.CurrentMessages[i] != nil {
			t.CurrentMessages[i].Release()
			t.CurrentMessages[i] = nil
		}
	}
	t.MsgMu.Unlock()
	t.Registry = nil
	t.Eng = nil
	t.Telemetry = nil
	t.EdgeIDs = nil
	t.Run = nil
	TraversalPool.Put(t)
}

func (t *WorkflowTraversal) Traverse(ctx context.Context, startNodeID string) {
	// The start node runs on the caller's goroutine. Spawning one and then
	// immediately waiting for it bought nothing: the caller has nothing else to
	// do until the walk finishes, and everything downstream still gets its own
	// goroutine through resolveEdge, which Wg.Wait below still covers.
	//
	// On a four-node graph that is one goroutine per message out of four, and
	// the whole traversal is only ~0.7% of engine CPU, so this is tidiness
	// rather than a fix — the measured cost of a workflow is allocation, not
	// scheduling.
	t.processNode(ctx, startNodeID)
	t.Wg.Wait()
}

// countAgainstBreakers records a failure against every circuit breaker that
// feeds the failed node.
//
// A breaker protects what it feeds, so its immediate downstream is what counts
// against it. Anything further along is deliberately not counted: a breaker
// three nodes upstream of a failure has no useful relationship to it, and
// guessing otherwise makes a control that trips for reasons nobody can trace.
//
// The reverse lookup runs only when something has failed. That is why the count
// ages out rather than resetting on success — resetting would put this on every
// successful message to serve a case that is rare by definition.
func (t *WorkflowTraversal) countAgainstBreakers(failedID string) {
	for parent, targets := range t.Adj {
		node := t.NodeMap[parent]
		if node == nil || node.Type != "circuit_breaker" {
			continue
		}
		if slices.Contains(targets, failedID) {
			t.Registry.RecordCircuitBreakerFailure(t.WorkflowID, parent)
		}
	}
}

// nodeWritesInline reports whether a sink node performs its own write, in which
// case the async writers must not write it again. It reads the same flag the
// sink executor reads (nodes/core/sink.go).
func nodeWritesInline(node *storage.WorkflowNode) bool {
	if node == nil {
		return false
	}
	seq, _ := node.Config["sequential"].(bool)
	return seq
}

// holdUntilAnswered pauses the workflow on a node that failed, when the
// workflow pauses on a failure, and runs the node again on each retry. It
// returns the last run's results. A skip returns the failure, with the message
// marked, so the park below keeps it; a stop returns the failure as it is, and
// the message stays on the source.
func (t *WorkflowTraversal) holdUntilAnswered(ctx context.Context, idx int, node *storage.WorkflowNode, msg hermod.Message,
	msgs []hermod.Message, branch string, err error) ([]hermod.Message, string, error) {
	for attempt := 1; err != nil && ctx.Err() == nil && t.Eng != nil; attempt++ {
		res, held, herr := t.Eng.HoldNodeFailure(ctx, node.ID, msg, err, attempt)
		if !held || herr != nil || res.Action == pkgengine.HaltSkip {
			return msgs, branch, err
		}
		// What the failed run produced is discarded: the retry's output is the
		// node's answer.
		for _, m := range msgs {
			m.Release()
		}
		msgs, branch, err = t.runNode(ctx, idx, node, msg)
	}
	return msgs, branch, err
}

func (t *WorkflowTraversal) processNode(ctx context.Context, currID string) {
	defer func() {
		if rec := recover(); rec != nil {
			// The node did not handle the message. Without this the walk could
			// read as filtered on purpose — a sibling branch's filter dropped
			// it — and the engine acknowledged a message no sink received.
			t.Unaccounted.Store(true)
			if t.Registry != nil && t.Registry.Logger() != nil {
				t.Registry.Logger().Error("Workflow node panicked during traversal",
					"workflow_id", t.WorkflowID, "node_id", currID,
					"panic", rec, "stack", string(debug.Stack()))
			}
			if t.Registry != nil {
				nodeDisplayName := currID
				if node, ok := t.NodeMap[currID]; ok {
					if label, ok := node.Config["label"].(string); ok && label != "" {
						nodeDisplayName = label
					}
				}
				t.Registry.BroadcastLog(t.WorkflowID, "ERROR",
					fmt.Sprintf("Node %s panicked: %v", nodeDisplayName, rec), "")
			}
		}
	}()

	if err := t.Eng.AcquireNode(ctx, currID); err != nil {
		// The node never ran, so whatever was waiting for it never arrives.
		// The only way this fails is the workflow stopping.
		t.Unaccounted.Store(true)
		if ctx.Err() != nil {
			t.Interrupted.Store(true)
			return
		}
		if t.Registry != nil && t.Registry.Logger() != nil {
			t.Registry.Logger().Error("Failed to acquire node semaphore", "workflow_id", t.WorkflowID, "node_id", currID, "error", err)
		}
		return
	}
	defer t.Eng.ReleaseNode(currID)

	t.MsgMu.Lock()
	idx := t.NodeIndex[currID]
	currMsg := t.CurrentMessages[idx]
	t.CurrentMessages[idx] = nil
	t.MsgMu.Unlock()

	currNode := t.NodeMap[currID]
	if currNode == nil || currMsg == nil {
		if currMsg != nil {
			currMsg.Release()
		}
		return
	}
	defer currMsg.Release()

	msgs, branch, err := t.runNode(ctx, idx, currNode, currMsg)
	if err != nil && ctx.Err() == nil && RoutesFailure(currNode) {
		// The workflow said what to do when this write fails, so the failure
		// is not held for an answer: the Failed output is the answer.
		defer func() {
			for _, m := range msgs {
				m.Release()
			}
		}()
		t.takeFailedOutput(ctx, currNode, currMsg, msgs, err)
		return
	}
	msgs, branch, err = t.holdUntilAnswered(ctx, idx, currNode, currMsg, msgs, branch, err)

	// Deferred, not trailing. This function recovers from panics in everything
	// below — which is deliberate, so one bad node cannot take the worker with
	// it — and a trailing release is exactly what that recovery skips. Every
	// message runNode produced would keep a reference it never gets back:
	// never pooled, holding its payload for the life of the process, and worst
	// under a fan-out, where one panic leaks one message per array item.
	defer func() {
		for _, m := range msgs {
			m.Release()
		}
	}()

	// A node that failed must not take the message with it.
	//
	// The dead-letter sink caught validation failures and sink write failures.
	// A node failing inside the workflow was logged and the message released, so
	// a workflow with a dead-letter sink configured still lost every message a
	// transformation, condition or wait rejected — and the log line looked
	// enough like handling that nobody would go looking.
	//
	// The message is dead-lettered here, while it is still alive: the deferred
	// release above frees it as soon as this function returns.
	// A node that failed because the workflow's context ended was cut off by
	// a stop or drain, not by anything wrong with the message or the node's
	// target. It is neither dead-lettered nor counted against a breaker: it
	// stays unaccounted, so the engine leaves it unacknowledged and the source
	// redelivers it on the next run.
	stopping := err != nil && ctx.Err() != nil

	if err != nil {
		if !stopping {
			t.countAgainstBreakers(currID)
		}
		// A failure is never a deliberate drop, whatever else the walk did.
		t.Unaccounted.Store(true)
		if stopping {
			t.Interrupted.Store(true)
		}
	}

	if err != nil && t.Eng != nil && !stopping {
		// Reported before the park: the park marks the message and a dry run
		// keeps nothing, and both are what DeadLettered must describe.
		parks := t.Eng.KeepsDeadLetters() && !t.Eng.IsDryRun()
		t.Eng.ReportFailure(pkgengine.Failure{NodeID: currNode.ID, Message: currMsg, Err: err, DeadLettered: parks})
		switch {
		case t.Eng.DeadLetterNodeFailure(ctx, currNode.ID, currMsg, err):
			t.DeadLettered.Store(true)
		case t.Eng.IsDryRun():
			// A dry run parks nothing, but it also acknowledges nothing, so the
			// message stays on the source and will be redelivered. Saying it was
			// lost here would be the opposite of what happened.
			t.Registry.BroadcastLog(t.WorkflowID, "WARN", fmt.Sprintf(
				"[DRY-RUN] Node %s failed; the message is left on the source rather than dead-lettered: %v",
				currNode.ID, err), currMsg.ID())
		default:
			t.Registry.BroadcastLog(t.WorkflowID, "ERROR", fmt.Sprintf(
				"Node %s failed and the workflow keeps no dead letters, so the message is lost: %v",
				currNode.ID, err), currMsg.ID())
		}
	}

	// If the current node is a sink, route the results to the writer — unless it
	// already wrote them itself.
	//
	// The sequential flag picks between two models. Off, this node is a
	// pass-through and the engine's sink writers do the write, so this routing
	// is the only thing that delivers anything. On, the executor writes inline
	// and returns the message so the success and error branches have something
	// to carry.
	//
	// Routing regardless of which model ran meant a sequential sink wrote inline
	// and then handed the same message to the writer: two deliveries per
	// message, for the life of the workflow. Worse on the failing path, where
	// the executor returns the message with the error branch and the writer then
	// retried a write the workflow had already been told had failed.
	if currNode.Type == "sink" && nodeWritesInline(currNode) {
		// Delivered, by this node, already. Nothing is routed — recording it is
		// the only thing that stops the engine treating the message as
		// undeliverable and leaving the source unacknowledged. A write that
		// failed records the opposite, and wins.
		if err == nil {
			t.InlineDelivered.Store(true)
		} else {
			t.InlineFailed.Store(true)
		}
	}

	if currNode.Type == "sink" && !nodeWritesInline(currNode) && err == nil && t.Eng != nil && t.Eng.IsDryRun() {
		t.simulateSink(ctx, currID, msgs)
	}

	if currNode.Type == "sink" && !nodeWritesInline(currNode) {
		t.RoutedMu.Lock()
		if sinkIdx, ok := t.SinkNodeToIndex[currID]; ok {
			for _, m := range msgs {
				// Several sink nodes can share one engine sink — the members
				// of a transaction that commit together — and inside it only
				// this says which database a row was built for.
				m.SetMetadata(hermod.MetaSinkNode, currID)
				m.Retain()
				t.Routed = append(t.Routed, pkgengine.RoutedMessage{
					SinkIndex: sinkIdx,
					Message:   m,
				})
			}
		} else {
			// The walk reached a sink node the engine has no sink for. Nothing
			// is routed, which is what a filter looks like from outside, and
			// it is the opposite: this message had somewhere to go.
			t.Unaccounted.Store(true)
		}
		t.RoutedMu.Unlock()
	}

	// The messages are released by the deferred loop above, whether this
	// returns or panics. They have either been routed or handed to
	// resolveEdge, which retains what it keeps.
	t.handleResults(ctx, currNode, msgs, branch, err)
}

// RoutesFailure reports whether node is a sink that writes inline and has
// something on its Failed output (prepareWorkflowNodes marks it).
func RoutesFailure(node *storage.WorkflowNode) bool {
	if node.Type != "sink" || !nodeWritesInline(node) {
		return false
	}
	routed, _ := node.Config["_failed_routed"].(bool)
	return routed
}

// takeFailedOutput sends the record down a continuing sink's Failed output.
//
// The failure still counts, against the breakers and in the error rate and
// alerts: a handled failure is a failure. What changes is what happens to the
// record. It is neither paused on nor dead-lettered, and it is acknowledged,
// because the steps on the Failed output are where the workflow deals with it.
// One warning is logged in place of the errors an unhandled failure gets.
func (t *WorkflowTraversal) takeFailedOutput(ctx context.Context, node *storage.WorkflowNode, msg hermod.Message, msgs []hermod.Message, err error) {
	t.countAgainstBreakers(node.ID)
	t.Eng.ReportFailure(pkgengine.Failure{NodeID: node.ID, Message: msg, Err: err})
	t.InlineDelivered.Store(true)
	t.Registry.BroadcastLog(t.WorkflowID, "WARN", fmt.Sprintf(
		"Sink %s could not write the record, so it took the Failed output: %v", nodeLabel(node), err), msg.ID())
	t.handleResults(ctx, node, msgs, "error", nil)
}

// nodeLabel is the name a person gave node, or its ID.
func nodeLabel(node *storage.WorkflowNode) string {
	if label, ok := node.Config["label"].(string); ok && label != "" {
		return label
	}
	return node.ID
}

func (t *WorkflowTraversal) runNode(ctx context.Context, idx int, node *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error) {
	if node.Type == "source" {
		t.Telemetry.count(idx)
		t.Telemetry.sample(idx, node.ID, msg, time.Time{})
		if t.Run != nil {
			t.Run.StepDone(node.ID, time.Now(), 0, nil, 1)
		}
		// Every message in the returned slice is owned by the caller, which
		// releases each one after handleResults — the same contract
		// Registry.RunWorkflowNode implements by retaining when it passes the
		// input straight through. Returning the input here without retaining it
		// made processNode release one reference more than it held: the message
		// went back to the pool while the runner and the routed sink references
		// were still using it, was re-acquired and refilled by the source, and
		// the stale owners then delivered the wrong payload. The symptom was
		// messages delivered twice while others were never delivered, with the
		// total conserved, and no error logged anywhere.
		msg.Retain()
		return []hermod.Message{msg}, "", nil
	}

	if t.Registry.IsDebuggerAttached(t.WorkflowID) {
		release := t.Telemetry.hold(idx)
		t.Registry.PauseForDebuggerContext(ctx, t.WorkflowID, node.ID, msg)
		release()
	}

	start := time.Now()
	// In flight from here to done, so a node that never returns shows as busy
	// rather than as idle.
	t.Telemetry.begin(idx, start)
	t.Run.StepStarted(node.ID, start)
	ended := false
	defer func() {
		// A panicking node is recovered by processNode; without this it would
		// stay in flight and read as hung for good.
		if !ended {
			t.Telemetry.end(idx, time.Now())
		}
	}()
	// The node's step records what it waited for (hermod.StepWait), which
	// RecordCompletedTraceStep reads back from this context. Only for a
	// message that is traced: the slot is two allocations per node per
	// message, and nothing reads it otherwise.
	if t.Eng.WillTrace(msg) {
		ctx = hermod.WithStepWait(ctx)
	}
	msgs, branch, err := t.Registry.RunWorkflowNodeContext(ctx, t.WorkflowID, node, msg)

	// Stamped when the node finished, not when it started. The step's payload is
	// the node's output, and a `pipeline` node's own steps record under their
	// transType at timestamps in between — so a start-stamped parent sorted
	// ahead of its own children carrying their result, and the viewer, which
	// rebuilds each "before" from the previous "after", showed the first child
	// dropping a field it had not yet produced. One instant for every fan-out
	// sibling: they did all finish together.
	done := time.Now()
	t.Telemetry.end(idx, done)
	ended = true
	t.Run.StepDone(node.ID, done, done.Sub(start), err, len(msgs))

	// Per-node count, errors and run time. The debugger pause above is
	// outside the measured span, so a breakpoint does not read as a slow node.
	t.Telemetry.observe(idx, done.Sub(start), err != nil)
	if err == nil && len(msgs) > 0 {
		t.Telemetry.sample(idx, node.ID, msgs[0], done)
	}

	if len(msgs) > 0 {
		for _, m := range msgs {
			t.Eng.RecordCompletedTraceStep(ctx, m, node.ID, start, done, nil, err)
		}
	} else {
		t.Eng.RecordCompletedTraceStep(ctx, msg, node.ID, start, done, nil, err)
	}

	return msgs, branch, err
}

// TakesEdge reports whether a node's output travels along an edge. A node that
// names a branch sends it only along the edges labelled for that branch and
// along unlabelled ones; a node that names none sends it along every edge.
//
// This traversal walks a live message by it and the editor's simulation walks a
// sample by it, so a preview cannot route differently from the workflow it
// previews. The simulation used to keep its own copy, which honoured a branch
// only for condition and switch nodes: a simulated router sent the sample down
// every route.
func TakesEdge(branch, label string) bool {
	return branch == "" || label == "" || label == branch
}

func (t *WorkflowTraversal) handleResults(ctx context.Context, node *storage.WorkflowNode, msgs []hermod.Message, branch string, err error) {
	// A node that failed sends nothing downstream — processNode has already
	// dead-lettered its message — so every out-edge is pruned. Returning without
	// walking them left them open, and a join downstream waited for an edge that
	// was never going to arrive while the message another branch brought it went
	// unwritten. A failed branch counts as finished, as an empty one does below.
	if err != nil {
		// A stop cancels every node in flight, and a merge behind one of them
		// then runs on half a message and fails too. Neither is wrong with the
		// node, and the message is redelivered (Interrupted), so neither is an
		// error.
		if ctx.Err() != nil {
			t.Registry.BroadcastLog(t.WorkflowID, "INFO", fmt.Sprintf(
				"Node %s was interrupted by the workflow stopping; the message will be redelivered", node.ID), "")
		} else {
			t.Registry.BroadcastLog(t.WorkflowID, "ERROR", fmt.Sprintf("Node %s failed: %v", node.ID, err), "")
		}
		for _, targetID := range t.Adj[node.ID] {
			t.pruneBranch(ctx, targetID)
		}
		return
	}

	// A node that returns more than one message has fanned out, and each of those
	// messages is an independent walk of everything downstream — that is the only
	// thing that makes a foreach node write one row per array item.
	//
	// This traversal cannot carry them: it holds a single message slot per node
	// and fires each node exactly once (CurrentMessages / Fired). Handing it all N
	// delivered the first message and silently dropped the rest — the fan-out node
	// itself was correct and unit-tested, the loss happened here. So the first
	// message stays in this traversal and every other one is walked by a traversal
	// of its own over the same graph, with its results merged back.
	if len(msgs) > 1 {
		t.forkFanout(ctx, node, msgs[1:], branch)
		msgs = msgs[:1]
	}

	// A node that emitted nothing has ended this walk, and why matters to what
	// the engine does with the message.
	if len(msgs) == 0 {
		if dropsOnPurpose(node) {
			t.Filtered.Store(true)
		} else {
			t.Unaccounted.Store(true)
		}
	}

	// A node that emitted nothing — a filter that dropped the message — sends
	// nothing along any edge, taken or not, so every edge is pruned. Delivering
	// one message per output resolved none of them, and a join downstream waited
	// for an edge that was never going to arrive while the message another branch
	// brought it went unwritten. The editor's simulation counts such an edge as
	// walked (simulation.forward); this is the same rule.
	targets := t.Adj[node.ID]
	nodeIdx := -1
	if t.Telemetry != nil {
		nodeIdx = t.NodeIndex[node.ID]
	}
	took := false
	for pos, targetID := range targets {
		if len(msgs) > 0 && TakesEdge(branch, t.edgeLabel(node.ID, targets, pos)) {
			took = true
			t.Telemetry.edge(nodeIdx, pos, len(msgs))
			if t.Run != nil {
				t.Run.Crossed(t.edgeID(node.ID, pos), len(msgs))
			}
			for _, msg := range msgs {
				// Clone the message if it's going to multiple targets to avoid data races
				// when nodes modify the message concurrently.
				passMsg := msg
				if len(targets) > 1 {
					passMsg = msg.Clone()
				}

				if edgeID := t.breakpointAt(node.ID, pos); edgeID != "" {
					t.holdAtEdge(ctx, edgeID, targetID, passMsg)
				} else {
					t.resolveEdge(ctx, targetID, passMsg)
				}

				// If we cloned, release the clone's initial reference count
				// as resolveEdge has already called Retain() if it stored it.
				if passMsg != msg {
					passMsg.Release()
				}
			}
		} else {
			t.pruneBranch(ctx, targetID)
		}
	}

	// The node has edges out and its result matched none of them: a condition
	// whose outcome was given nowhere to go. That is a filter by another name.
	if len(msgs) > 0 && len(targets) > 0 && !took {
		t.Filtered.Store(true)
	}
}

// breakpointAt returns the ID of the edge at source's pos-th out-edge if it
// carries a breakpoint and someone is attached to answer it, and "" otherwise.
// A workflow without breakpoints pays one length check.
//
// Nobody attached means nobody to answer: holding then would stall a production
// workflow for the full pause limit on every message.
func (t *WorkflowTraversal) breakpointAt(source string, pos int) string {
	if len(t.EdgeBreakpoints) == 0 {
		return ""
	}
	ids := t.EdgeIDs[source]
	if pos >= len(ids) || !t.EdgeBreakpoints[ids[pos]] {
		return ""
	}
	if !t.Registry.BreakpointsWatched(t.WorkflowID) {
		return ""
	}
	return ids[pos]
}

// holdAtEdge holds msg on a breakpoint edge until the debugger lets it go, then
// delivers it to targetID.
//
// It waits on a goroutine of its own, so sibling edges carry on and the source
// node's concurrency slot is not held for the length of the pause. Traverse
// still waits for it. The target is counted as having a message held before it,
// as the debugger's pause before a node is.
func (t *WorkflowTraversal) holdAtEdge(ctx context.Context, edgeID, targetID string, msg hermod.Message) {
	// The caller releases its reference as soon as this returns.
	msg.Retain()
	idx := t.NodeIndex[targetID]
	t.Wg.Go(func() {
		defer msg.Release()
		release := t.Telemetry.hold(idx)
		t.Registry.PauseAtEdge(ctx, t.WorkflowID, edgeID, targetID, msg)
		release()
		t.resolveEdge(ctx, targetID, msg)
	})
}

// edgeID is the canvas ID of source's pos-th out-edge, "" when it has none.
func (t *WorkflowTraversal) edgeID(source string, pos int) string {
	ids := t.EdgeIDs[source]
	if pos >= len(ids) {
		return ""
	}
	return ids[pos]
}

// edgeLabel is the label of the edge at targets[pos] in source's out-edges.
// Adj lists a target once per edge, so the k-th time a target appears is the
// k-th edge into it from source, and gets that edge's label. Looking the label
// up by the pair alone gave every edge between the two the last one's label: a
// switch whose REVISION and REJECTED cases both led to one node sent REJECTED
// there and stopped REVISION at the switch.
func (t *WorkflowTraversal) edgeLabel(source string, targets []string, pos int) string {
	labels := t.EdgeLabels[source+":"+targets[pos]]
	occurrence := 0
	for _, prev := range targets[:pos] {
		if prev == targets[pos] {
			occurrence++
		}
	}
	if occurrence < len(labels) {
		return labels[occurrence]
	}
	return ""
}

// dropsOnPurpose reports whether a node of this type emitting nothing means the
// workflow chose to deliver the message nowhere. A filter or validator that
// rejected it and a deduplicate that had seen it have. A node that emits
// nothing because it is holding the message — an approval, a wait, a collect —
// has not, and is not treated as though it had.
func dropsOnPurpose(node *storage.WorkflowNode) bool {
	switch node.Type {
	case "transformation", "validator", "deduplicate":
		return true
	}
	return false
}

// forkFanout walks the graph below node once for each extra fan-out message.
//
// It runs on its own goroutine so the fan-out node's concurrency slot is not
// held for the length of the walks below it — holding it would deadlock any
// graph whose downstream loops back. The extras are walked one at a time rather
// than all at once: an array field is attacker- or upstream-controlled, and a
// goroutine and a pooled traversal per element turns a 100k-row array into a
// memory incident. The first message is already walking in parallel with these.
func (t *WorkflowTraversal) forkFanout(ctx context.Context, node *storage.WorkflowNode, extras []hermod.Message, branch string) {
	// The caller releases msgs as soon as handleResults returns, so this
	// goroutine needs references of its own.
	owned := make([]hermod.Message, len(extras))
	for i, m := range extras {
		m.Retain()
		owned[i] = m
	}

	t.Wg.Go(func() {
		defer func() {
			for _, m := range owned {
				m.Release()
			}
		}()
		for _, m := range owned {
			t.walkFrom(ctx, node, m, branch)
		}
	})
}

// walkFrom runs one message through everything downstream of node in a
// traversal of its own, then folds that traversal's outcome into this one.
func (t *WorkflowTraversal) walkFrom(ctx context.Context, node *storage.WorkflowNode, msg hermod.Message, branch string) {
	child := Acquire(t.Registry, t.Eng, t.WorkflowID, t.NodeMap, t.Adj, t.NodeIndex,
		t.EdgeLabels, t.EdgeBreakpoints, t.InDegree, t.SinkNodeToIndex)
	child.Telemetry = t.Telemetry
	child.EdgeIDs = t.EdgeIDs
	child.Run = t.Run

	child.handleResults(ctx, node, []hermod.Message{msg}, branch, nil)
	child.Wg.Wait()

	// Routed messages carry a reference each; moving them hands that reference to
	// this traversal, whose caller releases them after the writers have run.
	t.RoutedMu.Lock()
	child.RoutedMu.Lock()
	t.Routed = append(t.Routed, child.Routed...)
	child.Routed = child.Routed[:0]
	child.RoutedMu.Unlock()
	t.RoutedMu.Unlock()

	// Acknowledgement is decided on the parent traversal, so an item delivered,
	// failed or dead-lettered down here has to be visible there.
	if child.InlineDelivered.Load() {
		t.InlineDelivered.Store(true)
	}
	if child.InlineFailed.Load() {
		t.InlineFailed.Store(true)
	}
	if child.Filtered.Load() {
		t.Filtered.Store(true)
	}
	if child.Unaccounted.Load() {
		t.Unaccounted.Store(true)
	}
	if child.Interrupted.Load() {
		t.Interrupted.Store(true)
	}
	if child.DeadLettered.Load() {
		t.DeadLettered.Store(true)
	}

	Release(child)
}

func (t *WorkflowTraversal) pruneBranch(ctx context.Context, targetID string) {
	idx := t.NodeIndex[targetID]
	newCount := atomic.AddInt32(&t.ResolvedCount[idx], 1)
	if newCount >= t.ReceivedCount[idx] {
		if atomic.CompareAndSwapInt32(&t.Fired[idx], 0, 1) {
			// Being the last edge in does not make a node unreached. A condition
			// whose false branch runs straight to the sink its true branch also
			// reaches, drawn in that order, delivers to the sink first and prunes
			// the true branch after — so the prune arrives last at a node that
			// already holds the message. Pruning it there dropped the message, and
			// the engine could only report it as delivered nowhere. resolveEdge
			// stores the message before it counts the edge, so a delivery that
			// happened is visible here.
			t.MsgMu.Lock()
			delivered := t.CurrentMessages[idx] != nil
			t.MsgMu.Unlock()
			if delivered {
				t.Wg.Go(func() { t.processNode(ctx, targetID) })
				return
			}
			// Reached only by pruned branches: prune what it feeds, too.
			t.Run.Skipped(targetID)
			for _, nextID := range t.Adj[targetID] {
				t.pruneBranch(ctx, nextID)
			}
		}
	} else {
		// Even if not yet fully resolved, we should check if there's any other path
		// that could still reach it. The current logic handles this by incrementing
		// ResolvedCount.
	}
}

func (t *WorkflowTraversal) resolveEdge(ctx context.Context, targetID string, msg hermod.Message) {
	idx := t.NodeIndex[targetID]
	targetNode := t.NodeMap[targetID]

	t.MsgMu.Lock()
	if t.CurrentMessages[idx] == nil {
		msg.Retain()
		t.CurrentMessages[idx] = msg
	} else {
		// A second branch has arrived at a node that fires once. Its work is
		// merged into the message waiting there, whatever the node is: keeping
		// only the first arrival ran the node on one branch's data and dropped
		// the other's with nothing to say so, while the editor's simulation
		// merged them (simulation.deliver) and showed both.
		dest := t.CurrentMessages[idx]
		mergeInto(dest, targetNode, msg)
		if targetNode != nil && targetNode.Type == "join" {
			for k, v := range msg.Metadata() {
				dest.SetMetadata(k, v)
			}
		}
	}
	t.MsgMu.Unlock()

	newCount := atomic.AddInt32(&t.ResolvedCount[idx], 1)
	if newCount >= t.ReceivedCount[idx] {
		if atomic.CompareAndSwapInt32(&t.Fired[idx], 0, 1) {
			t.Wg.Go(func() { t.processNode(ctx, targetID) })
		}
	}
}
