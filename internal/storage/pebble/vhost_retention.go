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
	"time"

	"github.com/gsoultan/caduceus/pebble"
	"github.com/gsoultan/hermod/internal/storage"
)

// PurgeAuditLogsForVHost deletes one vhost's audit rows older than before.
//
// The vhost and the time are read from each value. The key holds a time too,
// but not one this can range over: it is 999999999999999999 minus the Unix
// nanoseconds, which has been negative since 2001, so keys sort by the
// magnitude of a negative number rather than newest first.
func (s *pebbleStorage) PurgeAuditLogsForVHost(ctx context.Context, vhost string, before time.Time) error {
	if vhost == "" {
		return nil
	}
	return s.db.Write(ctx, func(batch *pebble.Batch) error {
		return s.db.Scan(ctx, pebble.Range{Lower: []byte("a:"), Upper: []byte("b:")}, func(key, value []byte) error {
			var a storage.AuditLog
			if !decodes(value, &a) || a.VHost != vhost || !a.Timestamp.Before(before) {
				return nil
			}
			return batch.Delete(key)
		})
	})
}
