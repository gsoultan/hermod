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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
)

// ErrPlatformConfig marks errors that stem from a misconfigured platform-url
// (empty, unparsable, unsupported scheme, or a scheme that disagrees with what
// the origin serves). These are deterministic — retrying will not help — so
// callers should fail fast rather than loop. Transient reachability failures
// are NOT wrapped with this sentinel.
var ErrPlatformConfig = errors.New("platform-url configuration error")

// WorkerAPIClient handles communication with the Hermod platform API.
type WorkerAPIClient struct {
	BaseURL    string
	Token      string
	HTTPClient *http.Client
}

func NewWorkerAPIClient(baseURL string, token string) *WorkerAPIClient {
	return &WorkerAPIClient{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		HTTPClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

// Ping performs a one-shot connectivity check against the platform API's
// /healthz endpoint. It returns an actionable error for the common
// misconfigurations — most notably a platform-url whose scheme does not match
// what the origin actually serves — so the worker can fail fast at startup
// instead of silently failing every sync cycle (see sync.go).
func (c *WorkerAPIClient) Ping(ctx context.Context) error {
	if c.BaseURL == "" {
		return fmt.Errorf("%w: platform-url is empty", ErrPlatformConfig)
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("%w: %q is not a valid absolute URL (expected e.g. http://host:8080)", ErrPlatformConfig, c.BaseURL)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("%w: %q has unsupported scheme %q (use http or https)", ErrPlatformConfig, c.BaseURL, u.Scheme)
	}

	resp, err := c.doRequest(ctx, http.MethodGet, "/healthz", nil)
	if err != nil {
		return c.describeConnError(u, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

// describeConnError turns a transport-level error into a message that points at
// the likely cause. The Go HTTP client reports a distinctive error when the
// configured scheme disagrees with what the origin serves; we translate that
// into a concrete remediation hint.
func (c *WorkerAPIClient) describeConnError(u *url.URL, err error) error {
	msg := err.Error()
	switch {
	// https client → plaintext-HTTP origin
	case strings.Contains(msg, "server gave HTTP response to HTTPS client"):
		return fmt.Errorf("%w: %q uses https but the origin responded with plaintext HTTP; "+
			"point the worker at the origin over http (e.g. http://%s) or terminate TLS at the origin: %w",
			ErrPlatformConfig, c.BaseURL, u.Host, err)
	// http client → TLS origin (TLS handshake bytes parsed as a malformed HTTP reply)
	case strings.Contains(msg, "malformed HTTP response"):
		return fmt.Errorf("%w: %q uses http but the origin appears to require TLS; "+
			"use https (e.g. https://%s): %w", ErrPlatformConfig, c.BaseURL, u.Host, err)
	default:
		return fmt.Errorf("cannot reach platform-url %q: %w", c.BaseURL, err)
	}
}

func (c *WorkerAPIClient) GetWorker(ctx context.Context, id string) (storage.Worker, error) {
	resp, err := c.doRequest(ctx, "GET", "/api/workers/"+id, nil)
	if err != nil {
		return storage.Worker{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return storage.Worker{}, storage.ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return storage.Worker{}, fmt.Errorf("API error: %s", resp.Status)
	}

	var w storage.Worker
	err = json.NewDecoder(resp.Body).Decode(&w)
	return w, err
}

func (c *WorkerAPIClient) CreateWorker(ctx context.Context, w storage.Worker) error {
	resp, err := c.doRequest(ctx, "POST", "/api/workers", w)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("API error: %s", resp.Status)
	}
	return nil
}

func (c *WorkerAPIClient) ListWorkflows(ctx context.Context, filter storage.CommonFilter) ([]storage.Workflow, int, error) {
	url := "/api/workflows"
	if filter.Limit > 0 {
		url = fmt.Sprintf("%s?page=%d&limit=%d&search=%s", url, filter.Page, filter.Limit, filter.Search)
	} else if filter.Limit == -1 {
		url = url + "?limit=0" // 0 means no limit in our storage implementation
	}

	resp, err := c.doRequest(ctx, "GET", url, nil)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("API error: %s", resp.Status)
	}

	var res struct {
		Data  []storage.Workflow `json:"data"`
		Total int                `json:"total"`
	}
	err = json.NewDecoder(resp.Body).Decode(&res)
	return res.Data, res.Total, err
}

func (c *WorkerAPIClient) GetWorkflow(ctx context.Context, id string) (storage.Workflow, error) {
	resp, err := c.doRequest(ctx, "GET", "/api/workflows/"+id, nil)
	if err != nil {
		return storage.Workflow{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return storage.Workflow{}, fmt.Errorf("API error: %s", resp.Status)
	}

	var wf storage.Workflow
	err = json.NewDecoder(resp.Body).Decode(&wf)
	return wf, err
}

// GetWorkflowVersion reads one saved version of a workflow: the sub-flow
// version a caller pins.
func (c *WorkerAPIClient) GetWorkflowVersion(ctx context.Context, id string, version int) (storage.WorkflowVersion, error) {
	resp, err := c.doRequest(ctx, "GET", "/api/workflows/"+url.PathEscape(id)+"/versions/"+strconv.Itoa(version), nil)
	if err != nil {
		return storage.WorkflowVersion{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return storage.WorkflowVersion{}, storage.ErrNotFound
	default:
		return storage.WorkflowVersion{}, fmt.Errorf("API error: %s", resp.Status)
	}

	var v storage.WorkflowVersion
	err = json.NewDecoder(resp.Body).Decode(&v)
	return v, err
}

func (c *WorkerAPIClient) UpdateWorkflow(ctx context.Context, wf storage.Workflow) error {
	resp, err := c.doRequest(ctx, "PUT", "/api/workflows/"+wf.ID, wf)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("API error: %s", resp.Status)
	}
	return nil
}

func (c *WorkerAPIClient) UpdateWorkflowStatus(ctx context.Context, id string, status string) error {
	payload := map[string]string{"status": status}
	resp, err := c.doRequest(ctx, "PATCH", fmt.Sprintf("/api/workflows/%s/status", id), payload)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("API error: %s", resp.Status)
	}
	return nil
}

// SetWorkflowHalt reports the pause a workflow running here is in, or clears
// it when h is nil, so the platform's page shows it and can answer it.
func (c *WorkerAPIClient) SetWorkflowHalt(ctx context.Context, id string, h *storage.WorkflowHalt) error {
	resp, err := c.doRequest(ctx, "PUT", fmt.Sprintf("/api/workflows/%s/halt", url.PathEscape(id)), h)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("API error: %s", resp.Status)
	}
	return nil
}

func (c *WorkerAPIClient) UpdateWorkflowStats(ctx context.Context, id string, processed, errors, lag uint64) error {
	payload := map[string]any{
		"processed": processed,
		"errors":    errors,
		"lag":       lag,
	}
	resp, err := c.doRequest(ctx, "PATCH", fmt.Sprintf("/api/workflows/%s/stats", id), payload)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("API error: %s", resp.Status)
	}
	return nil
}

func (c *WorkerAPIClient) GetSource(ctx context.Context, id string) (storage.Source, error) {
	resp, err := c.doRequest(ctx, "GET", "/api/sources/"+id, nil)
	if err != nil {
		return storage.Source{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return storage.Source{}, fmt.Errorf("API error: %s", resp.Status)
	}

	var s storage.Source
	err = json.NewDecoder(resp.Body).Decode(&s)
	return s, err
}

func (c *WorkerAPIClient) GetSink(ctx context.Context, id string) (storage.Sink, error) {
	resp, err := c.doRequest(ctx, "GET", "/api/sinks/"+id, nil)
	if err != nil {
		return storage.Sink{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return storage.Sink{}, fmt.Errorf("API error: %s", resp.Status)
	}

	var s storage.Sink
	err = json.NewDecoder(resp.Body).Decode(&s)
	return s, err
}

func (c *WorkerAPIClient) ListSources(ctx context.Context, filter storage.CommonFilter) ([]storage.Source, int, error) {
	url := "/api/sources"
	if filter.Limit > 0 {
		url = fmt.Sprintf("%s?page=%d&limit=%d&search=%s", url, filter.Page, filter.Limit, filter.Search)
	}

	resp, err := c.doRequest(ctx, "GET", url, nil)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("API error: %s", resp.Status)
	}

	var res struct {
		Data  []storage.Source `json:"data"`
		Total int              `json:"total"`
	}
	err = json.NewDecoder(resp.Body).Decode(&res)
	return res.Data, res.Total, err
}

func (c *WorkerAPIClient) ListSinks(ctx context.Context, filter storage.CommonFilter) ([]storage.Sink, int, error) {
	url := "/api/sinks"
	if filter.Limit > 0 {
		url = fmt.Sprintf("%s?page=%d&limit=%d&search=%s", url, filter.Page, filter.Limit, filter.Search)
	}

	resp, err := c.doRequest(ctx, "GET", url, nil)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("API error: %s", resp.Status)
	}

	var res struct {
		Data  []storage.Sink `json:"data"`
		Total int            `json:"total"`
	}
	err = json.NewDecoder(resp.Body).Decode(&res)
	return res.Data, res.Total, err
}

func (c *WorkerAPIClient) UpdateSource(ctx context.Context, src storage.Source) error {
	resp, err := c.doRequest(ctx, "PUT", "/api/sources/"+src.ID, src)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("API error: %s", resp.Status)
	}
	return nil
}

func (c *WorkerAPIClient) UpdateSink(ctx context.Context, snk storage.Sink) error {
	resp, err := c.doRequest(ctx, "PUT", "/api/sinks/"+snk.ID, snk)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("API error: %s", resp.Status)
	}
	return nil
}

func (c *WorkerAPIClient) UpdateWorkerHeartbeat(ctx context.Context, id string, res storage.WorkerResources) error {
	// The struct rather than a hand-built map: its JSON tags are the wire
	// contract the platform decodes, so a field added to one side cannot be
	// left off the other.
	resp, err := c.doRequest(ctx, "POST", fmt.Sprintf("/api/workers/%s/heartbeat", id), res)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("API error: %s", resp.Status)
	}
	return nil
}

func (c *WorkerAPIClient) DeleteWorker(ctx context.Context, id string) error {
	resp, err := c.doRequest(ctx, "DELETE", "/api/workers/"+id, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("API error: %s", resp.Status)
	}
	return nil
}

func (c *WorkerAPIClient) ListWorkers(ctx context.Context, filter storage.CommonFilter) ([]storage.Worker, int, error) {
	url := "/api/workers"
	if filter.Limit > 0 {
		url = fmt.Sprintf("%s?page=%d&limit=%d&search=%s", url, filter.Page, filter.Limit, filter.Search)
	}

	resp, err := c.doRequest(ctx, "GET", url, nil)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("API error: %s", resp.Status)
	}

	var res struct {
		Data  []storage.Worker `json:"data"`
		Total int              `json:"total"`
	}
	err = json.NewDecoder(resp.Body).Decode(&res)
	return res.Data, res.Total, err
}

func (c *WorkerAPIClient) CreateLog(ctx context.Context, log storage.Log) error {
	resp, err := c.doRequest(ctx, "POST", "/api/logs", log)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("API error: %s", resp.Status)
	}
	return nil
}

// CreateLogs ships a batch of workflow logs to the platform.
//
// A remote worker has no database, so its engines' logs exist only in its own
// process output unless they travel here — which is exactly the deployment
// where reading a worker's console is hardest. This used to be a no-op, and
// every workflow log a remote worker produced was accepted and discarded.
//
// A platform that predates the batch route answers 404. Workers and platforms
// are upgraded separately, so fall back to the per-log endpoint rather than
// going silent for the duration of a rollout.
func (c *WorkerAPIClient) CreateLogs(ctx context.Context, logs []storage.Log) error {
	if len(logs) == 0 {
		return nil
	}

	resp, err := c.doRequest(ctx, "POST", "/api/logs/batch", logs)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusCreated, http.StatusOK:
		return nil
	case http.StatusNotFound:
		// Older platform: send them one at a time.
		for _, l := range logs {
			if err := c.CreateLog(ctx, l); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("API error shipping %d logs: %s", len(logs), resp.Status)
	}
}

// Lease APIs for the platform-backed client. The platform does not yet expose
// dedicated lease endpoints; for an API-backed remote worker, assignment is
// already enforced by matching wf.WorkerID against the worker's GUID (see
// isWorkflowAssigned). In that model there is no separate lease backend that
// can be "lost", so acquire/renew report the lease as owned. Returning false
// here would make leaseRenewalLoop interpret every tick as "lease lost" and
// repeatedly tear down healthy engines (closing CDC sources), which is the
// worst possible default. Treating "no lease backend" as "always owned" keeps
// engines stable while remaining safe because real ownership is enforced by
// the explicit worker assignment.
func (c *WorkerAPIClient) AcquireWorkflowLease(ctx context.Context, workflowID, ownerID string, ttlSeconds int) (bool, error) {
	return true, nil
}

func (c *WorkerAPIClient) RenewWorkflowLease(ctx context.Context, workflowID, ownerID string, ttlSeconds int) (bool, error) {
	return true, nil
}

func (c *WorkerAPIClient) ReleaseWorkflowLease(ctx context.Context, workflowID, ownerID string) error {
	return nil
}

func (c *WorkerAPIClient) doRequest(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var bodyReader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		bodyReader = bytes.NewReader(b)
	}

	url := fmt.Sprintf("%s%s", c.BaseURL, path)
	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return nil, err
	}

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	if c.Token != "" {
		req.Header.Set("X-Worker-Token", c.Token)
	}

	return c.HTTPClient.Do(req)
}

// ReportLiveStatus sends the platform the live status of this worker's watched
// workflows, and returns which of its workflows someone has open there.
func (c *WorkerAPIClient) ReportLiveStatus(ctx context.Context, workerID string, report telemetry.LiveStatusReport) (telemetry.LiveStatusReply, error) {
	var reply telemetry.LiveStatusReply
	resp, err := c.doRequest(ctx, "POST", "/api/workers/"+url.PathEscape(workerID)+"/live-status", report)
	if err != nil {
		return reply, err
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		err := json.NewDecoder(resp.Body).Decode(&reply)
		return reply, err
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return reply, ErrLiveStatusUnsupported
	default:
		return reply, fmt.Errorf("API error reporting live status: %s", resp.Status)
	}
}
