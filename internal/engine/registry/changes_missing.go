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
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
)

// settingStore is the part of storage that keeps settings. Not every
// registry storage can (a worker's remote one may not).
type settingStore interface {
	GetSetting(ctx context.Context, key string) (string, error)
	SaveSetting(ctx context.Context, key, value string) error
}

var errCannotSaveSettings = errors.New("this storage cannot keep settings")

func (r *Registry) saveSetting(ctx context.Context, key, value string) error {
	s, ok := r.store().(settingStore)
	if !ok {
		return errCannotSaveSettings
	}
	return s.SaveSetting(ctx, key, value)
}

// changesMissingKey is the setting a workflow's unresolved gap is kept in.
func changesMissingKey(workflowID string) string { return "changes_missing:" + workflowID }

// recordChangesMissing keeps the gap the engine reported where the API can
// read it, and alerts, once per gap: the engine resends it on every tick.
func (r *Registry) recordChangesMissing(ctx context.Context, id string, gate *statusWriteGate, update telemetry.StatusUpdate) {
	gap := update.ChangesMissing
	if gap == nil || !gate.changed("changes_missing", gap.Table+"\x00"+gap.OldestKept) {
		return
	}
	if gap.SourceID == "" {
		g := *gap
		g.SourceID = update.SourceID
		gap = &g
	}
	raw, err := json.Marshal(gap)
	if err != nil {
		return
	}
	if err := r.saveSetting(ctx, changesMissingKey(id), string(raw)); err != nil {
		gate.forget("changes_missing")
		return
	}
	if r.notificationService == nil {
		return
	}
	wf, err := r.store().GetWorkflow(ctx, id)
	if err != nil {
		return
	}
	r.notificationService.NotifyLevel(ctx, "ERROR",
		wf.Name+" stopped: changes are missing from its source",
		gapMessage(gap), wf)
}

func gapMessage(g *hermod.ChangesMissing) string {
	msg := fmt.Sprintf("Changes to %s after %s can no longer be read: %s.", orAll(g.Table), when(g.LastReadAt, g.LastRead), g.Cause)
	msg += fmt.Sprintf(" The oldest change still kept is from %s.", when(g.OldestKeptAt, g.OldestKept))
	return msg + " The flow reads nothing more until you choose: re-read the tables, or continue and accept the gap. Open the flow to choose."
}

func orAll(table string) string {
	if table == "" {
		return "the source"
	}
	return table
}

func when(t time.Time, pos string) string {
	if t.IsZero() {
		return pos
	}
	return t.Format("Mon 2 Jan 15:04 MST") + " (" + pos + ")"
}

// ChangesMissing is the gap a workflow's source reported and nobody has
// resolved yet; nil when there is none.
func (r *Registry) ChangesMissing(ctx context.Context, workflowID string) (*hermod.ChangesMissing, error) {
	s, ok := r.store().(settingStore)
	if !ok {
		return nil, nil
	}
	raw, err := s.GetSetting(ctx, changesMissingKey(workflowID))
	if err != nil || raw == "" {
		return nil, nil //nolint:nilerr // a setting that is not there is no gap
	}
	var gap hermod.ChangesMissing
	if err := json.Unmarshal([]byte(raw), &gap); err != nil {
		return nil, err
	}
	return &gap, nil
}

// ClearChangesMissing forgets a workflow's gap once a person has chosen
// how to go on.
func (r *Registry) ClearChangesMissing(ctx context.Context, workflowID string) error {
	return r.saveSetting(ctx, changesMissingKey(workflowID), "")
}

// ErrNoChangesMissing: the workflow has no unresolved gap.
var ErrNoChangesMissing = errors.New("this workflow has no missing changes to resolve")

// AcceptChangesMissing records on the source that a person accepted the
// workflow's gap, so the source continues from the oldest change still
// kept, and forgets the gap. The caller restarts the workflow, which is
// when the source reads the setting. A later gap is reported again: it is
// past a newer oldest position than the one accepted.
func (r *Registry) AcceptChangesMissing(ctx context.Context, workflowID string) (*hermod.ChangesMissing, error) {
	gap, err := r.ChangesMissing(ctx, workflowID)
	if err != nil {
		return nil, err
	}
	if gap == nil {
		return nil, ErrNoChangesMissing
	}
	src, err := r.store().GetSource(ctx, gap.SourceID)
	if err != nil {
		return nil, fmt.Errorf("the source that lost changes: %w", err)
	}
	cfg := maps.Clone(src.Config)
	if cfg == nil {
		cfg = map[string]string{}
	}
	cfg[gapAcceptedKey] = gap.OldestKept
	src.Config = cfg
	if err := r.store().UpdateSource(ctx, src); err != nil {
		return nil, err
	}
	return gap, r.ClearChangesMissing(ctx, workflowID)
}

// gapAcceptedKey is the source setting the SQL Server source reads (see
// mssql.SetAcceptedGap).
const gapAcceptedKey = "gap_accepted_lsn"
