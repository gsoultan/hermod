// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package api

import "testing"

// The change capture watcher is only a feature if something runs it. Its
// unit tests drive Scan by hand; this asserts the real construction path
// starts it and Stop ends it, which no test of the watcher itself can see.
func TestNewServerStartsTheCDCWatch(t *testing.T) {
	s := NewServer(nil, nil, nil, "", nil)

	if s.cdcWatch == nil || s.stopCDCWatch == nil {
		t.Fatal("NewServer did not start the change capture watcher; " +
			"nobody would be warned about a change log that no one reads")
	}

	s.Stop()
	if s.stopCDCWatch != nil {
		t.Error("Stop left the change capture watcher running")
	}
}
