// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package guard

import "runtime/debug"

// Recover passes a panic on the calling goroutine to report as a *PanicError.
// It must be deferred directly — defer guard.Recover("...", report) — because
// recover only stops a panic when called by the deferred function itself.
// report runs on the panicking goroutine and must not block.
func Recover(where string, report func(error)) {
	rec := recover()
	if rec == nil {
		return
	}
	report(&PanicError{Where: where, Value: rec, Stack: debug.Stack()})
}
