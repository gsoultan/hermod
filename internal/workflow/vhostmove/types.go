// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package vhostmove decides, and carries out, what happens to a workflow's
// connections when the workflow is saved under another virtual host.
//
// A workflow's transformation steps are part of its own row and always go with
// it. Its sources and sinks are separate records that carry their own vhost, so
// a move used to leave them behind: invisible on the Connections page of the
// new vhost, blank in its editor, and counted as unused in the old one.
//
// Each connection the workflow uses from the vhost it is leaving gets one of
// four actions, in this order:
//
//   - UseExisting: the new vhost already holds the same connection (same kind,
//     type and settings once each side's secrets are filled in). The workflow
//     is pointed at it, and the old one is deleted if nothing else uses it.
//   - Copy: another workflow still uses it. The new vhost gets a copy.
//   - Move: nothing else uses it. It changes vhost, keeping its id.
//   - Keep: it cannot be copied without changing what the workflow reads, so it
//     stays where it is and is shared across the two vhosts. That is a source
//     whose stream position is tied to its record (CDC, or any stored state),
//     and a connection linked to others (a batch_sql source and its database, a
//     txgroup or failover sink and its members) when any of them is shared.
//
// Connections in a third vhost, "default" included, are left alone.
package vhostmove

import (
	"context"

	"github.com/gsoultan/hermod/internal/storage"
)

// Action is what a move does to one connection.
type Action string

const (
	UseExisting Action = "use_existing"
	Copy        Action = "copy"
	Move        Action = "move"
	Keep        Action = "keep"
)

// Connection kinds.
const (
	KindSource = "source"
	KindSink   = "sink"
)

// Reasons an action was chosen, for the UI to word.
const (
	ReasonSameConnection = "same_connection"
	ReasonUsedElsewhere  = "used_elsewhere"
	ReasonUnused         = "unused"
	ReasonPositionBound  = "position_bound"
	ReasonLinked         = "linked"
)

// Problem kinds. Any problem refuses the move.
const (
	ProblemConnectionSecret = "connection_secret"
	ProblemStepSecret       = "step_secret"
)

// Ref names a record.
type Ref struct {
	ID    string `json:"id"`
	Name  string `json:"name,omitempty"`
	VHost string `json:"vhost,omitempty"`
}

// Item is the decision for one connection.
type Item struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Action Action `json:"action"`
	Reason string `json:"reason"`
	// NodeIDs are the workflow's steps that name this connection.
	NodeIDs []string `json:"node_ids,omitempty"`
	// UsedBy are the other workflows that use it. A workflow outside the two
	// vhosts of the move is listed with its vhost and no name.
	UsedBy []Ref `json:"used_by,omitempty"`
	// Target is the connection a UseExisting points the workflow at.
	Target *Ref `json:"target,omitempty"`
	// DeleteOld: a UseExisting deletes this connection after the save.
	DeleteOld bool `json:"delete_old,omitempty"`

	// Set once the move has been carried out.
	NewID   string `json:"new_id,omitempty"`
	NewName string `json:"new_name,omitempty"`
	Deleted bool   `json:"deleted,omitempty"`
	// Note says what did not go as planned without failing the move, such as
	// an old connection that could not be deleted.
	Note string `json:"note,omitempty"`
}

// SubflowCall is a step that calls another workflow. The called workflow is
// not moved or copied: a copy would split its logic in two.
type SubflowCall struct {
	NodeID    string `json:"node_id"`
	SubflowID string `json:"subflow_id"`
	Name      string `json:"name,omitempty"`
	VHost     string `json:"vhost,omitempty"`
}

// Problem refuses the move until it is fixed.
type Problem struct {
	Kind    string `json:"kind"`
	Subject string `json:"subject,omitempty"`
	Message string `json:"message"`
}

// Plan is the whole decision for one move.
type Plan struct {
	From     string        `json:"from"`
	To       string        `json:"to"`
	Items    []Item        `json:"items"`
	Subflows []SubflowCall `json:"subflows,omitempty"`
	Problems []Problem     `json:"problems,omitempty"`
}

// Moving reports whether the plan is for a change of vhost at all.
func (p Plan) Moving() bool { return p.From != p.To }

// Secrets resolves references for a vhost. The registry implements it; nil
// skips the secret checks and treats any setting holding a reference as
// different from every other.
type Secrets interface {
	ResolveSecrets(ctx context.Context, vhost string, config map[string]string) (map[string]string, error)
	CheckStepSecrets(ctx context.Context, wf storage.Workflow) error
}

// Reader is the storage a plan reads.
type Reader interface {
	ListWorkflows(ctx context.Context, filter storage.CommonFilter) ([]storage.Workflow, int, error)
	ListSources(ctx context.Context, filter storage.CommonFilter) ([]storage.Source, int, error)
	ListSinks(ctx context.Context, filter storage.CommonFilter) ([]storage.Sink, int, error)
	GetSource(ctx context.Context, id string) (storage.Source, error)
	GetSink(ctx context.Context, id string) (storage.Sink, error)
}

// Store is the storage a move writes.
type Store interface {
	Reader
	CreateSource(ctx context.Context, src storage.Source) error
	CreateSink(ctx context.Context, snk storage.Sink) error
	DeleteSource(ctx context.Context, id string) error
	DeleteSink(ctx context.Context, id string) error
}

// Updater changes a connection's vhost. The registry implements it so its
// cached copy of the connection is dropped with the change.
type Updater interface {
	UpdateSource(ctx context.Context, src storage.Source) error
	UpdateSink(ctx context.Context, snk storage.Sink) error
}
