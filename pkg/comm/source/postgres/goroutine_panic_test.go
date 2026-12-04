// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package postgres

import (
	"testing"
	"time"

	"github.com/gsoultan/hermod/pkg/comm/guard"
)

// The CDC stream and the query poller run on the source's own goroutines, so
// a panic in either — the decoder meeting a record it does not expect — ended
// the process and every workflow on it. It must reach Read as an error, which
// fails this workflow alone.
func TestAPanicOnTheSourcesGoroutineReachesRead(t *testing.T) {
	p := &PostgresSource{errChan: make(chan error, 10)}
	p.goGuarded("postgres CDC stream", func() { panic("a record the decoder did not expect") })
	p.wg.Wait()

	select {
	case err := <-p.errChan:
		if !guard.IsPanic(err) {
			t.Fatalf("Read would get %v, want the panic", err)
		}
	case <-time.After(time.Second):
		t.Fatal("the panic never reached Read")
	}
}
