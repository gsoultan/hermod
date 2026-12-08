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
//
// The secrets the moving parts read (the steps, and the connections moved or
// copied) follow the same idea. One the new vhost lacks is copied there; one
// it already has is left alone, even when its value differs. The old vhost's
// copy is removed after the save when, read again then, nothing there reads it
// any more: no workflow, connection or ML model, and not Hermod itself. Only a
// secret nothing answers, in either vhost or globally, refuses the move.
package vhostmove

import (
	"context"
	"slices"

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
	// ProblemMissingSecret is a secret the moving parts need that neither
	// vhost holds, nor the global manager: there is nothing to copy.
	ProblemMissingSecret = "missing_secret"
)

// SecretAction is what a move does to one secret the moving parts read.
type SecretAction string

const (
	// SecretCopy: the new vhost has none by the name, so the old vhost's is
	// copied. RemoveOld says whether the old one is then removed.
	SecretCopy SecretAction = "copy"
	// SecretExists: the new vhost has one by the name with the same value. It
	// is left alone.
	SecretExists SecretAction = "exists"
	// SecretDiffers: the new vhost has one by the name with another value. It
	// is left alone, so the workflow reads the new vhost's value from now on.
	SecretDiffers SecretAction = "differs"
	// SecretGlobal: neither vhost holds it; the global manager answers it in
	// every vhost.
	SecretGlobal SecretAction = "global"
	// SecretMissing: nothing answers it. It refuses the move until the new
	// vhost has a value.
	SecretMissing SecretAction = "missing"
)

// Secret is the decision for one secret: one the workflow's steps read, or a
// connection that is moved or copied. Its value never leaves the server.
type Secret struct {
	Name   string       `json:"name"`
	Action SecretAction `json:"action"`
	// ReadBy are the steps and connections of the move that read it.
	ReadBy []string `json:"read_by,omitempty"`
	// UsedBy is what still reads it in the old vhost once the move is made:
	// workflows, connections, ML models, and Hermod's own uses.
	UsedBy []string `json:"used_by,omitempty"`
	// RemoveOld: the old vhost holds it and nothing there will read it, so
	// it is removed after the save.
	RemoveOld bool `json:"remove_old,omitempty"`

	// Kept: the person asked to keep the old vhost's copy.
	Kept bool `json:"kept,omitempty"`
	// Set once the move has been carried out.
	Copied  bool   `json:"copied,omitempty"`
	Removed bool   `json:"removed,omitempty"`
	Note    string `json:"note,omitempty"`
}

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
	// Secrets is set when the storage holds vhost secrets (Planner.Vault).
	Secrets  []Secret  `json:"secrets,omitempty"`
	Problems []Problem `json:"problems,omitempty"`
}

// Moving reports whether the plan is for a change of vhost at all.
func (p Plan) Moving() bool { return p.From != p.To }

// KeepOld marks the named secrets to stay in the old vhost even though
// nothing there reads them. Names the plan does not hold are ignored.
func (p Plan) KeepOld(names []string) {
	for i := range p.Secrets {
		if p.Secrets[i].RemoveOld && slices.Contains(names, p.Secrets[i].Name) {
			p.Secrets[i].RemoveOld, p.Secrets[i].Kept = false, true
		}
	}
}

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

// Vault is the storage of each vhost's own secrets: storage.VHostSecretStore.
type Vault interface {
	GetVHostSecret(ctx context.Context, vhost, name string) (storage.VHostSecret, error)
	PutVHostSecret(ctx context.Context, secret storage.VHostSecret) error
	DeleteVHostSecret(ctx context.Context, vhost, name string) error
}

// ModelLister is implemented by storage that holds ML models, each of which
// can name a secret of its vhost as its token.
type ModelLister interface {
	ListMLModels(ctx context.Context, vhost string) ([]storage.MLModel, error)
}

// Updater changes a connection's vhost. The registry implements it so its
// cached copy of the connection is dropped with the change.
type Updater interface {
	UpdateSource(ctx context.Context, src storage.Source) error
	UpdateSink(ctx context.Context, snk storage.Sink) error
}
