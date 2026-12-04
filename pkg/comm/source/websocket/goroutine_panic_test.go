// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package websocket

import (
	"context"
	"testing"
	"time"

	"github.com/gsoultan/hermod/pkg/comm/guard"
)

// Each frame's answer is written by a goroutine of its own. A panic there —
// here, an answer with nothing to wait on — ended the process and every
// workflow on it. It must reach Read as an error instead.
func TestAPanicAnsweringAFrameReachesRead(t *testing.T) {
	s := New("ws://127.0.0.1:1/unused", nil, nil, time.Second, time.Second, 0, time.Hour, time.Hour, 0)
	t.Cleanup(func() { _ = s.Close() })

	s.answer(t.Context(), nil, "frame-1", nil, time.Second)

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if _, err := s.Read(ctx); !guard.IsPanic(err) {
		t.Fatalf("Read returned %v, want the panic", err)
	}
}
