// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package interfaces

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
)

type RegistryStorage interface {
	GetSource(ctx context.Context, id string) (storage.Source, error)
	GetSink(ctx context.Context, id string) (storage.Sink, error)
	GetWorkflow(ctx context.Context, id string) (storage.Workflow, error)
	ListWorkflows(ctx context.Context, filter storage.CommonFilter) ([]storage.Workflow, int, error)
	ListSources(ctx context.Context, filter storage.CommonFilter) ([]storage.Source, int, error)
	ListSinks(ctx context.Context, filter storage.CommonFilter) ([]storage.Sink, int, error)
	ListWorkers(ctx context.Context, filter storage.CommonFilter) ([]storage.Worker, int, error)

	CreateFormSubmission(ctx context.Context, sub storage.FormSubmission) error
	ListFormSubmissions(ctx context.Context, filter storage.FormSubmissionFilter) ([]storage.FormSubmission, int, error)
	UpdateFormSubmissionStatus(ctx context.Context, id string, status string) error
	UpdateWorkflow(ctx context.Context, wf storage.Workflow) error
	UpdateWorkflowStatus(ctx context.Context, id string, status string) error
	UpdateWorkflowStats(ctx context.Context, id string, processed, errors, lag uint64) error
	UpdateSourceStatus(ctx context.Context, id string, status string) error
	UpdateSinkStatus(ctx context.Context, id string, status string) error
	CreateLog(ctx context.Context, log storage.Log) error
	CreateLogs(ctx context.Context, logs []storage.Log) error
	DeleteLogs(ctx context.Context, filter storage.LogFilter) error
	UpdateSource(ctx context.Context, src storage.Source) error
	UpdateSourceState(ctx context.Context, id string, state map[string]string) error
	UpdateSink(ctx context.Context, snk storage.Sink) error
	UpdateNodeState(ctx context.Context, workflowID, nodeID string, state any) error
	GetNodeStates(ctx context.Context, workflowID string) (map[string]any, error)
	RecordTraceStep(ctx context.Context, workflowID, messageID string, step hermod.TraceStep) error
	PurgeLogs(ctx context.Context, before time.Time) error
	PurgeAuditLogs(ctx context.Context, before time.Time) error
	PurgeMessageTraces(ctx context.Context, retention storage.TraceRetention) error
	DeleteWorkflowMessageTraces(ctx context.Context, workflowID string) error

	CreateApproval(ctx context.Context, app storage.Approval) error
	GetApproval(ctx context.Context, id string) (storage.Approval, error)
	UpdateApprovalStatus(ctx context.Context, id string, status string, processedBy string, notes string, formData map[string]any) error

	CreateSuspendedMessage(ctx context.Context, m storage.SuspendedMessage) error
	ListSuspendedMessages(ctx context.Context, workflowID string, before time.Time) ([]storage.SuspendedMessage, error)
	DeleteSuspendedMessage(ctx context.Context, id string) error

	GetDashboardStats(ctx context.Context, vhost string) (storage.DashboardStats, error)
}

type NodeContext interface {
	BroadcastLiveMessage(workflowID, nodeID string, msg hermod.Message, isError bool, errMsg string)
	BroadcastLog(workflowID, level, msg, msgID string)
	ApplyTransformation(ctx context.Context, msg hermod.Message, transType string, config map[string]any) (hermod.Message, error)
	ContextWithPipelineSnapshot(ctx context.Context) context.Context
	EvaluateConditions(msg hermod.Message, conditions []map[string]any) bool
	Storage() RegistryStorage
	StateStore() hermod.StateStore
	GetNodeState(key string) (any, bool)
	SetNodeState(key string, val any)
	GetSink(workflowID, nodeID string) (hermod.Sink, bool)
}

// InlineSinkWriter is a NodeContext that writes a sink node's record through
// the running engine, with the sink's retry settings. A sink node that writes
// inline uses it when offered; without it, the node calls the sink once.
//
// ok is false when the workflow has no running engine or no sink for the node.
type InlineSinkWriter interface {
	WriteSinkInline(ctx context.Context, workflowID, nodeID string, msg hermod.Message, wantAnswer bool) (res InlineWrite, ok bool, err error)
}

// SinkPreviewer is a NodeContext that can show, in a preview, the answer a
// sink node's write would give, by writing and rolling back
// (hermod.PreviewingSink). ok is false when the node's sink cannot do that,
// and the preview shows a sample instead.
type SinkPreviewer interface {
	PreviewSinkAnswer(ctx context.Context, workflowID string, node *storage.WorkflowNode, msg hermod.Message) (answer map[string]any, ok bool, err error)
}

// InlineWrite is what an inline write reports.
type InlineWrite struct {
	// Answer is what the destination answered, or nil.
	Answer map[string]any
	// AnswerField is where the sink puts its answer when the workflow names
	// no field (hermod.AnswerFieldOf).
	AnswerField string
	Attempts    int
	Duration    time.Duration
}

type NodeExecutor interface {
	Execute(ctx context.Context, nctx NodeContext, workflowID string, node *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error)
}

// ApprovalResumer is implemented by a node executor that suspends a message on
// an approval of its own, rather than through an approval node, and has to
// pick up where it stopped when a person decides.
//
// An approval node's work is done once it has asked, so its message resumes on
// the node after it. A node that asked part-way through its work (an agent
// waiting to run a write tool) resumes inside itself instead: the registry
// hands it back the approval record it created and the decision, and routes
// whatever it returns from there.
//
// decision is the reviewer's verdict as the approval endpoint recorded it
// ("approved" or "rejected"). It never comes from the message, so message
// data cannot approve anything.
type ApprovalResumer interface {
	NodeExecutor
	ResumeApproval(ctx context.Context, nctx NodeContext, workflowID string, node *storage.WorkflowNode, msg hermod.Message, app storage.Approval, decision string) ([]hermod.Message, string, error)
}

var (
	executorsMu sync.RWMutex
	executors   = make(map[string]NodeExecutor)
)

// RegisterNodeExecutor registers a node executor for a given node type.
func RegisterNodeExecutor(nodeType string, executor NodeExecutor) {
	executorsMu.Lock()
	defer executorsMu.Unlock()
	executors[nodeType] = executor
}

// NodeExecutorTypes lists the node types that have an executor, sorted.
func NodeExecutorTypes() []string {
	executorsMu.RLock()
	defer executorsMu.RUnlock()
	return slices.Sorted(maps.Keys(executors))
}

// GetNodeExecutor retrieves a node executor for a given node type.
func GetNodeExecutor(nodeType string) (NodeExecutor, bool) {
	executorsMu.RLock()
	defer executorsMu.RUnlock()
	e, ok := executors[nodeType]
	return e, ok
}

// PreviewSafe is implemented by node executors that may be run against a sample
// message in the workflow editor.
//
// The editor's "Test" button needs to run a node outside a workflow, and most
// nodes must not be run that way: a sink writes to the destination for real, an
// approval records a request somebody has to answer, a stateful node mutates
// state a running workflow depends on. Pressing a button in an editor is not
// consent to any of that.
//
// Implementing this is a claim about the executor: given a message and its own
// config it decides an outcome, touching no storage, no state store, no sink,
// and broadcasting nothing. The routing nodes qualify because deciding a branch
// is all they do.
//
// It is a marker rather than something inferred from the executor's behaviour,
// for the same reason tombstone tags are listed rather than detected: a
// property worth trusting should be declared, not guessed at from a signal that
// happens to correlate today.
type PreviewSafe interface {
	NodeExecutor

	// PreviewSafeNode is a marker. It does nothing and is never called.
	PreviewSafeNode()
}

// GetPreviewSafeExecutor returns the executor registered for nodeType if it has
// declared itself safe to run in a preview. A node that exists but has not
// declared it returns false, which callers should report differently from a
// node that does not exist at all -- one is a limitation, the other a typo.
func GetPreviewSafeExecutor(nodeType string) (NodeExecutor, bool) {
	e, ok := GetNodeExecutor(nodeType)
	if !ok {
		return nil, false
	}
	if _, safe := e.(PreviewSafe); !safe {
		return nil, false
	}
	return e, true
}
