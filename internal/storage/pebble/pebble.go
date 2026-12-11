// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package pebble

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/caduceus/pebble"
	"github.com/gsoultan/caduceus/pebble/upgrade"
	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
)

const (
	// defaultCacheBytes bounds Pebble's block cache. This memory lives off the
	// Go heap, so GOMEMLIMIT/GOGC never reclaim it; capping it explicitly keeps
	// Hermod within its lightweight resident-set budget.
	defaultCacheBytes int64 = 32 << 20 // 32 MB
	// defaultMemTableBytes bounds the in-memory write buffer.
	defaultMemTableBytes uint64 = 8 << 20 // 8 MB
	// defaultMaxOpenFiles caps the number of open SSTable file descriptors.
	defaultMaxOpenFiles = 256
	// defaultL0CompactionThreshold compacts level 0 at two files rather than
	// Pebble's four, so fewer small tables and overwritten values are held.
	defaultL0CompactionThreshold = 2
)

// pebbleStorage keeps logs, audit rows and message traces in an embedded
// Pebble store, through caduceus's driver.
type pebbleStorage struct {
	db *pebble.DB
}

func NewPebbleStorage(path string) (storage.Storage, error) {
	if path == "" {
		return nil, errors.New("pebble storage path cannot be empty")
	}
	if err := os.MkdirAll(path, 0755); err != nil {
		return nil, fmt.Errorf("failed to create pebble directory %s: %w", path, err)
	}
	ctx := context.Background()
	db, err := openStore(ctx, newConfig(path))
	if err != nil {
		return nil, err
	}
	s := &pebbleStorage{db: db}
	for _, prefix := range []string{logKeyPrefix, auditKeyPrefix} {
		if err := s.rekeyLegacyTimeKeys(ctx, prefix); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("rekeying pebble %q rows: %w", prefix, err)
		}
	}
	return s, nil
}

// openStore opens the store, first moving one written by Pebble v1 (every
// store Hermod made before it used caduceus's driver, at Pebble v1's default
// format) to a format the driver's Pebble v2 reads. The upgrade is in place
// and keeps every key; a store that needs none costs a directory listing.
func openStore(ctx context.Context, config *pebble.Config) (*pebble.DB, error) {
	db, err := pebble.NewDB(ctx, config)
	if !errors.Is(err, pebble.ErrFormatTooOld) {
		return db, err
	}
	if _, err := upgrade.Upgrade(ctx, config.Dir); err != nil {
		return nil, fmt.Errorf("upgrading the pebble store in %s from Pebble v1's format: %w", config.Dir, err)
	}
	return pebble.NewDB(ctx, config)
}

// newConfig returns conservative, explicitly-bounded options so the engine's
// off-heap footprint (block cache, memtables, compaction buffers, open files)
// stays small and predictable instead of using the driver's larger defaults.
// Pebble's own defaults already stop writes at two queued memtables and run
// one compaction at a time, which is what Hermod set before.
func newConfig(path string) *pebble.Config {
	return &pebble.Config{
		Dir:                   path,
		CacheSize:             cacheBytesFromEnv(),
		MemTableSize:          defaultMemTableBytes,
		MaxOpenFiles:          defaultMaxOpenFiles,
		L0CompactionThreshold: defaultL0CompactionThreshold,
	}
}

// cacheBytesFromEnv allows operators to tune the block cache via
// HERMOD_PEBBLE_CACHE_MB, falling back to a small default. Invalid or
// non-positive values are ignored so a misconfiguration cannot disable the
// cache or set an unbounded size.
func cacheBytesFromEnv() int64 {
	if v := os.Getenv("HERMOD_PEBBLE_CACHE_MB"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return n << 20
		}
	}
	return defaultCacheBytes
}

func (s *pebbleStorage) Init(ctx context.Context) error {
	return nil
}

func (s *pebbleStorage) Ping(ctx context.Context) error {
	return s.db.Ping(ctx)
}

func (s *pebbleStorage) Close() error {
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

// Log methods

func (s *pebbleStorage) CreateLog(ctx context.Context, l storage.Log) error {
	if l.ID == "" {
		l.ID = uuid.New().String()
	}
	if l.Timestamp.IsZero() {
		l.Timestamp = time.Now()
	}
	data, err := json.Marshal(l)
	if err != nil {
		return err
	}
	// Key: l:<reverse_timestamp>:<uuid>
	return s.db.Set(ctx, timeKey(logKeyPrefix, l.Timestamp, l.ID), data)
}

func (s *pebbleStorage) CreateLogs(ctx context.Context, logs []storage.Log) error {
	return s.db.Write(ctx, func(batch *pebble.Batch) error {
		for _, l := range logs {
			if l.ID == "" {
				l.ID = uuid.New().String()
			}
			if l.Timestamp.IsZero() {
				l.Timestamp = time.Now()
			}
			data, err := json.Marshal(l)
			if err != nil {
				return err
			}
			if err := batch.Set(timeKey(logKeyPrefix, l.Timestamp, l.ID), data); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *pebbleStorage) ListLogs(ctx context.Context, filter storage.LogFilter) ([]storage.Log, int, error) {
	var logs []storage.Log
	err := s.db.Scan(ctx, pebble.Range{Lower: []byte("l:"), Upper: []byte("m:")}, func(key, value []byte) error {
		var l storage.Log
		if !decodes(value, &l) {
			return nil
		}

		// Apply filters
		if !filter.Since.IsZero() && l.Timestamp.Before(filter.Since) {
			return nil
		}
		if !filter.Until.IsZero() && !l.Timestamp.Before(filter.Until) {
			return nil
		}
		if filter.SourceID != "" && l.SourceID != filter.SourceID {
			return nil
		}
		if filter.SinkID != "" && l.SinkID != filter.SinkID {
			return nil
		}
		if filter.WorkflowID != "" && l.WorkflowID != filter.WorkflowID {
			return nil
		}
		if filter.WithoutWorkflow && l.WorkflowID != "" {
			return nil
		}
		if filter.Level != "" && l.Level != filter.Level {
			return nil
		}
		if filter.Action != "" && l.Action != filter.Action {
			return nil
		}
		if filter.Search != "" {
			search := strings.ToLower(filter.Search)
			if !strings.Contains(strings.ToLower(l.Message), search) &&
				!strings.Contains(strings.ToLower(l.Action), search) &&
				!strings.Contains(strings.ToLower(l.SourceID), search) &&
				!strings.Contains(strings.ToLower(l.SinkID), search) &&
				!strings.Contains(strings.ToLower(l.WorkflowID), search) {
				return nil
			}
		}

		logs = append(logs, l)
		return nil
	})
	if err != nil {
		return nil, 0, err
	}

	total := len(logs)
	// Pagination
	start := 0
	if filter.Limit > 0 {
		if filter.Page > 1 {
			start = (filter.Page - 1) * filter.Limit
		}
		if start >= len(logs) {
			return []storage.Log{}, total, nil
		}
		end := min(start+filter.Limit, len(logs))
		logs = logs[start:end]
	} else if len(logs) > 100 {
		logs = logs[:100]
	}

	return logs, total, nil
}

func (s *pebbleStorage) DeleteLogs(ctx context.Context, filter storage.LogFilter) error {
	return s.db.Write(ctx, func(batch *pebble.Batch) error {
		return s.db.Scan(ctx, pebble.Range{Lower: []byte("l:"), Upper: []byte("m:")}, func(key, value []byte) error {
			var l storage.Log
			if !decodes(value, &l) {
				return nil
			}

			if !deleteFilterMatches(l, filter) {
				return nil
			}
			return batch.Delete(key)
		})
	})
}

// decodes reads a stored row into v and reports whether it could. A row that
// does not decode is skipped by every scan, not an error that ends it.
func decodes(value []byte, v any) bool {
	return json.Unmarshal(value, v) == nil
}

// deleteFilterMatches reports whether DeleteLogs removes l. Unlike ListLogs it
// ignores Search: a delete is by what a row is, not by free text.
func deleteFilterMatches(l storage.Log, filter storage.LogFilter) bool {
	switch {
	case !filter.Since.IsZero() && l.Timestamp.Before(filter.Since),
		!filter.Until.IsZero() && !l.Timestamp.Before(filter.Until),
		filter.SourceID != "" && l.SourceID != filter.SourceID,
		filter.SinkID != "" && l.SinkID != filter.SinkID,
		filter.WorkflowID != "" && l.WorkflowID != filter.WorkflowID,
		filter.WithoutWorkflow && l.WorkflowID != "",
		filter.Level != "" && l.Level != filter.Level,
		filter.Action != "" && l.Action != filter.Action:
		return false
	}
	return true
}

func (s *pebbleStorage) PurgeLogs(ctx context.Context, before time.Time) error {
	return s.purgeTimeKeysBefore(ctx, logKeyPrefix, before)
}

// Audit Log methods

func (s *pebbleStorage) CreateAuditLog(ctx context.Context, a storage.AuditLog) error {
	if a.ID == "" {
		a.ID = uuid.New().String()
	}
	if a.Timestamp.IsZero() {
		a.Timestamp = time.Now()
	}
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	// Key: a:<reverse_timestamp>:<uuid>
	return s.db.Set(ctx, timeKey(auditKeyPrefix, a.Timestamp, a.ID), data)
}

func (s *pebbleStorage) ListAuditLogs(ctx context.Context, filter storage.AuditFilter) ([]storage.AuditLog, int, error) {
	var logs []storage.AuditLog
	err := s.db.Scan(ctx, pebble.Range{Lower: []byte("a:"), Upper: []byte("b:")}, func(key, value []byte) error {
		var a storage.AuditLog
		if !decodes(value, &a) {
			return nil
		}

		if filter.From != nil && a.Timestamp.Before(*filter.From) {
			return nil
		}
		if filter.To != nil && !a.Timestamp.Before(*filter.To) {
			return nil
		}
		if filter.VHost != "" && a.VHost != filter.VHost {
			return nil
		}
		if filter.UserID != "" && a.UserID != filter.UserID {
			return nil
		}
		if filter.Action != "" && a.Action != filter.Action {
			return nil
		}
		if filter.EntityType != "" && a.EntityType != filter.EntityType {
			return nil
		}
		if filter.EntityID != "" && a.EntityID != filter.EntityID {
			return nil
		}

		logs = append(logs, a)
		return nil
	})
	if err != nil {
		return nil, 0, err
	}

	total := len(logs)
	start := 0
	if filter.Limit > 0 {
		if filter.Page > 1 {
			start = (filter.Page - 1) * filter.Limit
		}
		if start >= len(logs) {
			return []storage.AuditLog{}, total, nil
		}
		end := min(start+filter.Limit, len(logs))
		logs = logs[start:end]
	}

	return logs, total, nil
}

func (s *pebbleStorage) PurgeAuditLogs(ctx context.Context, before time.Time) error {
	return s.purgeTimeKeysBefore(ctx, auditKeyPrefix, before)
}

// Trace methods

func (s *pebbleStorage) RecordTraceStep(ctx context.Context, workflowID, messageID string, step hermod.TraceStep) error {
	key := fmt.Sprintf("t:%s:%s", workflowID, messageID)
	var trace storage.StoredTrace
	err := s.db.GetFunc(ctx, []byte(key), func(val []byte) error {
		_ = json.Unmarshal(val, &trace)
		return nil
	})
	if errors.Is(err, pebble.ErrNotFound) {
		trace = storage.StoredTrace{
			WorkflowID: workflowID,
			MessageID:  messageID,
			CreatedAt:  time.Now(),
		}
	} else if err != nil {
		return err
	}

	// The step names its payload; the payload is filed once per distinct
	// content. This used to append the whole hermod.TraceStep, which carries
	// Before as well as After — the payload chain twice, and undeduped.
	//
	// It matters more here than anywhere else: this is a read-modify-write of
	// the entire trace on every step, so the document is rewritten once per
	// node. Halving it and deduping the rest shrinks every one of those
	// rewrites, not just the last.
	stored, payloadKey, blob := storage.PackTraceStep(step)
	trace.Steps = append(trace.Steps, stored)
	if payloadKey != "" {
		if trace.Payloads == nil {
			trace.Payloads = make(map[string][]byte, 4)
		}
		trace.Payloads[payloadKey] = blob
	}

	data, err := json.Marshal(trace)
	if err != nil {
		return err
	}
	return s.db.Set(ctx, []byte(key), data)
}

func (s *pebbleStorage) GetMessageTrace(ctx context.Context, workflowID, messageID string) (storage.MessageTrace, error) {
	key := fmt.Sprintf("t:%s:%s", workflowID, messageID)
	var trace storage.StoredTrace
	err := s.db.GetFunc(ctx, []byte(key), func(val []byte) error {
		return json.Unmarshal(val, &trace)
	})
	if errors.Is(err, pebble.ErrNotFound) {
		return storage.MessageTrace{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.MessageTrace{}, err
	}
	return trace.UnpackTrace(), nil
}

func (s *pebbleStorage) ListMessageTraces(ctx context.Context, workflowID string, f storage.TraceFilter) ([]storage.MessageTrace, error) {
	limit, offset := f.Limit, f.Offset
	var traces []storage.MessageTrace
	prefix := []byte(fmt.Sprintf("t:%s:", workflowID))
	err := s.db.Scan(ctx, pebble.Range{Prefix: prefix}, func(key, value []byte) error {
		var doc storage.StoredTrace
		if !decodes(value, &doc) {
			return nil
		}
		// Summary only. The list shows when a trace started and how big it is;
		// decompressing every payload of every trace to answer that would be
		// the sequential scan the SQL backends added a parent table to avoid.
		traces = append(traces, storage.MessageTrace{
			ID:         doc.ID,
			WorkflowID: doc.WorkflowID,
			MessageID:  doc.MessageID,
			CreatedAt:  doc.CreatedAt,
			StepCount:  len(doc.Steps),
			ErrorCount: doc.ErrorCount(),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Sort by CreatedAt desc before applying paging so the order is stable.
	sort.Slice(traces, func(i, j int) bool {
		return traces[i].CreatedAt.After(traces[j].CreatedAt)
	})

	if offset < 0 {
		offset = 0
	}
	if offset >= len(traces) {
		return []storage.MessageTrace{}, nil
	}
	traces = traces[offset:]
	if limit > 0 && len(traces) > limit {
		traces = traces[:limit]
	}
	return traces, nil
}

func (s *pebbleStorage) PurgeMessageTraces(ctx context.Context, retention storage.TraceRetention) error {
	return s.db.Write(ctx, func(batch *pebble.Batch) error {
		return s.db.Scan(ctx, pebble.Range{Lower: []byte("t:"), Upper: []byte("u:")}, func(key, value []byte) error {
			var trace storage.StoredTrace
			if !decodes(value, &trace) {
				return nil
			}
			// Per workflow: a cutoff only ever decides its own workflow's
			// traces. A workflow with no window keeps everything.
			if cutoff, ok := retention.Keep[trace.WorkflowID]; ok &&
				trace.CreatedAt.Before(cutoff) {
				return batch.Delete(key)
			}
			// Traces of a workflow that no longer exists are unreachable and
			// nothing else reclaims them — but only act when the caller could
			// see every workflow.
			if retention.LiveIsComplete && writtenBefore(trace.CreatedAt, retention) {
				if _, alive := retention.Live[trace.WorkflowID]; !alive {
					if err := batch.Delete(key); err != nil {
						return err
					}
				}
			}
			return nil
		})
	})
}

// writtenBefore reports whether a trace predates the sweep's workflow list,
// so an absent workflow can be trusted to be a deleted one rather than one
// created since.
func writtenBefore(at time.Time, retention storage.TraceRetention) bool {
	cutoff, bounded := retention.OrphanCutoff()
	return !bounded || at.Before(cutoff)
}

func (s *pebbleStorage) DeleteWorkflowMessageTraces(ctx context.Context, workflowID string) error {
	// One range tombstone over the workflow's keys, the same range the loop
	// that read and deleted each one covered.
	prefix := []byte("t:" + workflowID + ":")
	return s.db.DeleteRange(ctx, prefix, append(append([]byte{}, prefix...), 0xff))
}

// Stubs for non-log methods

func (s *pebbleStorage) ListSources(ctx context.Context, filter storage.CommonFilter) ([]storage.Source, int, error) {
	return nil, 0, errors.New("not implemented")
}
func (s *pebbleStorage) CreateSource(ctx context.Context, src storage.Source) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) UpdateSource(ctx context.Context, src storage.Source) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) UpdateSourceStatus(ctx context.Context, id string, status string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) UpdateSourceState(ctx context.Context, id string, state map[string]string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) UpdateSourceSample(ctx context.Context, id string, sample string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) DeleteSource(ctx context.Context, id string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) GetSource(ctx context.Context, id string) (storage.Source, error) {
	return storage.Source{}, errors.New("not implemented")
}
func (s *pebbleStorage) ListSinks(ctx context.Context, filter storage.CommonFilter) ([]storage.Sink, int, error) {
	return nil, 0, errors.New("not implemented")
}
func (s *pebbleStorage) CreateSink(ctx context.Context, snk storage.Sink) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) UpdateSink(ctx context.Context, snk storage.Sink) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) UpdateSinkStatus(ctx context.Context, id string, status string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) DeleteSink(ctx context.Context, id string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) GetSink(ctx context.Context, id string) (storage.Sink, error) {
	return storage.Sink{}, errors.New("not implemented")
}
func (s *pebbleStorage) ListUsers(ctx context.Context, filter storage.CommonFilter) ([]storage.User, int, error) {
	return nil, 0, errors.New("not implemented")
}
func (s *pebbleStorage) CreateUser(ctx context.Context, user storage.User) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) UpdateUser(ctx context.Context, user storage.User) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) DeleteUser(ctx context.Context, id string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) GetUser(ctx context.Context, id string) (storage.User, error) {
	return storage.User{}, errors.New("not implemented")
}
func (s *pebbleStorage) GetUserByUsername(ctx context.Context, username string) (storage.User, error) {
	return storage.User{}, errors.New("not implemented")
}
func (s *pebbleStorage) GetUserByEmail(ctx context.Context, email string) (storage.User, error) {
	return storage.User{}, errors.New("not implemented")
}
func (s *pebbleStorage) ListVHosts(ctx context.Context, filter storage.CommonFilter) ([]storage.VHost, int, error) {
	return nil, 0, errors.New("not implemented")
}
func (s *pebbleStorage) CreateVHost(ctx context.Context, vhost storage.VHost) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) UpdateVHost(ctx context.Context, vhost storage.VHost) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) DeleteVHost(ctx context.Context, id string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) GetVHost(ctx context.Context, id string) (storage.VHost, error) {
	return storage.VHost{}, errors.New("not implemented")
}
func (s *pebbleStorage) ListWorkflows(ctx context.Context, filter storage.CommonFilter) ([]storage.Workflow, int, error) {
	return nil, 0, errors.New("not implemented")
}
func (s *pebbleStorage) ListWorkspaces(ctx context.Context) ([]storage.Workspace, error) {
	return nil, errors.New("not implemented")
}
func (s *pebbleStorage) CreateWorkspace(ctx context.Context, ws storage.Workspace) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) UpdateWorkspace(ctx context.Context, ws storage.Workspace) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) ClearWorkspaceAssignments(ctx context.Context, workspaceID string) (int, error) {
	return 0, errors.New("not implemented")
}
func (s *pebbleStorage) GetWorkspace(ctx context.Context, id string) (storage.Workspace, error) {
	return storage.Workspace{}, errors.New("not implemented")
}
func (s *pebbleStorage) DeleteWorkspace(ctx context.Context, id string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) CreateWorkflow(ctx context.Context, wf storage.Workflow) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) UpdateWorkflow(ctx context.Context, wf storage.Workflow) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) UpdateWorkflowStatus(ctx context.Context, id string, status string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) UpdateWorkflowStats(ctx context.Context, id string, processed, numErrors, lag uint64) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) DeleteWorkflow(ctx context.Context, id string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) GetWorkflow(ctx context.Context, id string) (storage.Workflow, error) {
	return storage.Workflow{}, errors.New("not implemented")
}
func (s *pebbleStorage) AcquireWorkflowLease(ctx context.Context, workflowID, ownerID string, ttlSeconds int) (bool, error) {
	return false, errors.New("not implemented")
}
func (s *pebbleStorage) RenewWorkflowLease(ctx context.Context, workflowID, ownerID string, ttlSeconds int) (bool, error) {
	return false, errors.New("not implemented")
}
func (s *pebbleStorage) ReleaseWorkflowLease(ctx context.Context, workflowID, ownerID string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) ListWorkers(ctx context.Context, filter storage.CommonFilter) ([]storage.Worker, int, error) {
	return nil, 0, errors.New("not implemented")
}
func (s *pebbleStorage) CreateWorker(ctx context.Context, worker storage.Worker) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) UpdateWorker(ctx context.Context, worker storage.Worker) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) UpdateWorkerHeartbeat(ctx context.Context, id string, res storage.WorkerResources) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) DeleteWorker(ctx context.Context, id string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) GetWorker(ctx context.Context, id string) (storage.Worker, error) {
	return storage.Worker{}, errors.New("not implemented")
}
func (s *pebbleStorage) ListWebhookRequests(ctx context.Context, filter storage.WebhookRequestFilter) ([]storage.WebhookRequest, int, error) {
	return nil, 0, errors.New("not implemented")
}
func (s *pebbleStorage) CreateWebhookRequest(ctx context.Context, req storage.WebhookRequest) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) GetWebhookRequest(ctx context.Context, id string) (storage.WebhookRequest, error) {
	return storage.WebhookRequest{}, errors.New("not implemented")
}
func (s *pebbleStorage) DeleteWebhookRequests(ctx context.Context, filter storage.WebhookRequestFilter) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) CreateFormSubmission(ctx context.Context, sub storage.FormSubmission) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) ListFormSubmissions(ctx context.Context, filter storage.FormSubmissionFilter) ([]storage.FormSubmission, int, error) {
	return nil, 0, errors.New("not implemented")
}
func (s *pebbleStorage) GetFormSubmission(ctx context.Context, id string) (storage.FormSubmission, error) {
	return storage.FormSubmission{}, errors.New("not implemented")
}
func (s *pebbleStorage) UpdateFormSubmissionStatus(ctx context.Context, id string, status string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) DeleteFormSubmissions(ctx context.Context, filter storage.FormSubmissionFilter) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) GetSetting(ctx context.Context, key string) (string, error) {
	return "", errors.New("not implemented")
}
func (s *pebbleStorage) SaveSetting(ctx context.Context, key string, value string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) UpdateNodeState(ctx context.Context, workflowID, nodeID string, state any) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) GetNodeStates(ctx context.Context, workflowID string) (map[string]any, error) {
	return nil, errors.New("not implemented")
}
func (s *pebbleStorage) ListSchemas(ctx context.Context, name string) ([]storage.Schema, error) {
	return nil, errors.New("not implemented")
}
func (s *pebbleStorage) ListAllSchemas(ctx context.Context) ([]storage.Schema, error) {
	return nil, errors.New("not implemented")
}
func (s *pebbleStorage) GetSchema(ctx context.Context, name string, version int) (storage.Schema, error) {
	return storage.Schema{}, errors.New("not implemented")
}
func (s *pebbleStorage) GetLatestSchema(ctx context.Context, name string) (storage.Schema, error) {
	return storage.Schema{}, errors.New("not implemented")
}
func (s *pebbleStorage) CreateSchema(ctx context.Context, schema storage.Schema) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) CreateWorkflowVersion(ctx context.Context, version storage.WorkflowVersion) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) ListWorkflowVersions(ctx context.Context, workflowID string) ([]storage.WorkflowVersion, error) {
	return nil, errors.New("not implemented")
}
func (s *pebbleStorage) GetWorkflowVersion(ctx context.Context, workflowID string, version int) (storage.WorkflowVersion, error) {
	return storage.WorkflowVersion{}, errors.New("not implemented")
}
func (s *pebbleStorage) CreateOutboxItem(ctx context.Context, item storage.OutboxItem) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) ListOutboxItems(ctx context.Context, status string, limit int) ([]storage.OutboxItem, error) {
	return nil, errors.New("not implemented")
}
func (s *pebbleStorage) DeleteOutboxItem(ctx context.Context, id string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) UpdateOutboxItem(ctx context.Context, item storage.OutboxItem) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) GetLineage(ctx context.Context) ([]storage.LineageEdge, error) {
	return nil, errors.New("not implemented")
}
func (s *pebbleStorage) ListPlugins(ctx context.Context) ([]storage.Plugin, error) {
	return nil, errors.New("not implemented")
}
func (s *pebbleStorage) GetPlugin(ctx context.Context, id string) (storage.Plugin, error) {
	return storage.Plugin{}, errors.New("not implemented")
}
func (s *pebbleStorage) InstallPlugin(ctx context.Context, id string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) UninstallPlugin(ctx context.Context, id string) error {
	return errors.New("not implemented")
}

func (s *pebbleStorage) GetDashboardStats(ctx context.Context, vhost string) (storage.DashboardStats, error) {
	return storage.DashboardStats{}, errors.New("not implemented")
}

// Dashboard history is not implemented on this backend, consistent with
// GetDashboardStats above.
//
// The write paths report that honestly rather than returning nil: a recorder
// that silently succeeds without storing anything would leave the caller
// believing it has history it cannot read back. The read returns an empty
// series instead of an error, the way ListSuspendedMessages does, so a
// dashboard pointed at this backend renders an empty chart rather than
// gaining a new failing request.
//
// They wrap hermod.ErrNotSupported rather than returning a bare error so the
// caller can tell "this backend will never do this" from "this write failed".
// The registry samples every five seconds on every node: without that
// distinction it retries forever and logs each failure, and the backend that
// stores no history at all becomes the one that writes the most to disk.
func (s *pebbleStorage) RecordDashboardSample(ctx context.Context, sample storage.DashboardSample) error {
	return fmt.Errorf("%w: pebble does not store dashboard history", hermod.ErrNotSupported)
}

func (s *pebbleStorage) GetDashboardHistory(ctx context.Context, vhost string, since time.Time, limit int) ([]storage.DashboardSample, error) {
	return nil, nil
}

func (s *pebbleStorage) PurgeDashboardHistory(ctx context.Context, before time.Time) error {
	return fmt.Errorf("%w: pebble does not store dashboard history", hermod.ErrNotSupported)
}
func (s *pebbleStorage) ListApprovals(ctx context.Context, filter storage.ApprovalFilter) ([]storage.Approval, int, error) {
	return nil, 0, errors.New("not implemented")
}
func (s *pebbleStorage) CreateApproval(ctx context.Context, app storage.Approval) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) GetApproval(ctx context.Context, id string) (storage.Approval, error) {
	return storage.Approval{}, errors.New("not implemented")
}
func (s *pebbleStorage) UpdateApprovalStatus(ctx context.Context, id string, status string, processedBy string, notes string, formData map[string]any) error {
	return errors.New("not implemented")
}

func (s *pebbleStorage) CreateSuspendedMessage(ctx context.Context, m storage.SuspendedMessage) error {
	return errors.New("not implemented")
}

func (s *pebbleStorage) ListSuspendedMessages(ctx context.Context, workflowID string, before time.Time) ([]storage.SuspendedMessage, error) {
	return nil, nil
}

func (s *pebbleStorage) DeleteSuspendedMessage(ctx context.Context, id string) error {
	return errors.New("not implemented")
}
func (s *pebbleStorage) DeleteApproval(ctx context.Context, id string) error {
	return errors.New("not implemented")
}

// ReEncryptSecrets is not implemented, consistent with the rest of the source
// and sink surface on this backend.
func (s *pebbleStorage) ReEncryptSecrets(ctx context.Context, newKey string) error {
	return errors.New("not implemented")
}
