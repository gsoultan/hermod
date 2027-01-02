// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package storage

import (
	"context"
	"errors"
	"time"

	"github.com/gsoultan/hermod/pkg/llm/connections"
)

// AISettings is a vhost's saved AI connections and its data residency rule.
// They are one record, so that a connection and the rule it is held to are
// never read half changed.
type AISettings struct {
	VHost string `json:"vhost"`
	connections.Settings

	// Revision counts the saves. A save names the revision it was made from,
	// so that of two people editing at once the second is told rather than
	// undoing the first.
	Revision  int64     `json:"revision"`
	UpdatedBy string    `json:"updated_by,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitzero"`
}

var (
	// ErrAISettingsUnsupported is returned when the configured backend
	// cannot store AI connections.
	ErrAISettingsUnsupported = errors.New("this storage backend cannot hold AI connections")
	// ErrAISettingsConflict is returned by PutAISettings when somebody else
	// saved since the revision the caller read.
	ErrAISettingsConflict = errors.New("the vhost's AI settings were changed by someone else in the meantime")
)

// ValidateAISettings reports what is wrong with the settings before they are
// saved.
func ValidateAISettings(s AISettings) error {
	if s.VHost == "" || s.VHost == "all" {
		return errors.New("AI settings belong to one vhost: name it")
	}
	return s.Validate()
}

// AISettingsStore is implemented by a storage backend that can hold AI
// connections. Like AIBudgetStore it is separate from Storage; callers find
// it with a type assertion.
type AISettingsStore interface {
	// GetAISettings returns the vhost's settings, or ErrNotFound.
	GetAISettings(ctx context.Context, vhost string) (AISettings, error)
	// PutAISettings saves s over the revision it names (0 when the vhost has
	// none yet), or returns ErrAISettingsConflict.
	PutAISettings(ctx context.Context, s AISettings) error
	// DeleteAISettings removes the vhost's connections and its rule.
	DeleteAISettings(ctx context.Context, vhost string) error
}
