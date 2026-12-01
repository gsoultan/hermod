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

import "testing"

// The change capture watcher alerts about databases, not workflows, and
// must send through the same channels the registry's own alerts use.
// Without an accessor it would build a second notification service with
// its own dedupe window, and the same problem could be sent twice.
func TestNotifierIsTheRegistrysOwnService(t *testing.T) {
	r := NewRegistry(nil)
	if r.Notifier() == nil {
		t.Fatal("Notifier() = nil, want the registry's notification service")
	}
	if r.Notifier() != r.notificationService {
		t.Fatal("Notifier() returned a service other than the registry's own")
	}
}
