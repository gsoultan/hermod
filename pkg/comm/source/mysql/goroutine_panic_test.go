// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mysql

import (
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/guard"
)

// A panic on the binlog reader — canal runs the event handler on it — used to
// end the process and every workflow on it. Recovered, it must reach Read.
func TestAPanicOnTheBinlogReaderReachesRead(t *testing.T) {
	m := &MySQLSource{errChan: make(chan error, 10)}
	func() {
		defer guard.Recover("mysql binlog reader", m.reportPanic)
		panic("a binlog event the handler did not expect")
	}()
	select {
	case err := <-m.errChan:
		if !guard.IsPanic(err) {
			t.Fatalf("Read would get %v, want the panic", err)
		}
	default:
		t.Fatal("the panic never reached Read")
	}
}
