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

	"github.com/gsoultan/hermod/internal/storage"
)

// sourceToStart is the source a workflow starts from, read from storage
// rather than the cache. Its state (a binlog file and offset, an LSN) is
// written by every Ack straight to storage and never to the cache, so a
// cached copy carries the position from whenever it was cached: a flow
// stopped and started in the same process resumed from there, or from "now"
// when nothing was saved yet, and skipped what was written while it was
// stopped. A start is rare, so one read per source costs nothing.
//
// When storage cannot be reached the cached copy is used, as before, so a
// worker that has lost its control plane can still start what it knows.
// A source that no longer exists is not served from the cache.
func (r *Registry) sourceToStart(ctx context.Context, id string) (storage.Source, error) {
	if r.store() == nil {
		return r.GetSourceConfig(ctx, id)
	}
	src, err := r.store().GetSource(ctx, id)
	if err == nil {
		r.sourceCacheMu.Lock()
		r.sourceCache[id] = src
		r.sourceCacheMu.Unlock()
		return src, nil
	}
	if errors.Is(err, storage.ErrNotFound) {
		return storage.Source{}, err
	}
	r.sourceCacheMu.RLock()
	cached, ok := r.sourceCache[id]
	r.sourceCacheMu.RUnlock()
	if ok {
		return cached, nil
	}
	return storage.Source{}, err
}
