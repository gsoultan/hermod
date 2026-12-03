// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package source

import (
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/guard"
)

// CreateSession runs on a goroutine of its own so the caller's context can
// cut the wait short. A panic in it — here, no cluster at all — ended the
// process and every workflow on it. It must come back as the connect error.
func TestAPanicWhileConnectingToCassandraIsAnError(t *testing.T) {
	session, err := ConnectGocql(t.Context(), nil)
	if session != nil {
		t.Fatal("got a session from no cluster")
	}
	if !guard.IsPanic(err) {
		t.Fatalf("ConnectGocql returned %v, want the panic as an error", err)
	}
}
