// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package guard keeps a panic on a connector's own goroutine from ending the
// process.
//
// The engine recovers panics on the goroutines it runs. A connector that starts
// goroutines of its own — a replication reader, a consumer loop, a backfill —
// runs them outside every one of those, so a panic there ended the whole
// process and every workflow on it. Recover turns such a panic into a
// *PanicError; the connector hands it to its workflow through the error path
// its Read or Write already has, and the engine fails that workflow alone.
package guard

import (
	"errors"
	"fmt"
)

// PanicError is a panic recovered on a connector's goroutine.
type PanicError struct {
	// Where names the goroutine, for the log: "postgres CDC stream".
	Where string
	// Value is what was passed to panic.
	Value any
	// Stack is the panicking goroutine's stack at the time of the panic.
	Stack []byte
}

func (e *PanicError) Error() string {
	return fmt.Sprintf("panic in %s: %v", e.Where, e.Value)
}

// IsPanic reports whether err is, or wraps, a *PanicError.
func IsPanic(err error) bool {
	var pe *PanicError
	return errors.As(err, &pe)
}

// StackOf returns the panicking goroutine's stack when err is, or wraps, a
// *PanicError, and "" otherwise.
func StackOf(err error) string {
	var pe *PanicError
	if errors.As(err, &pe) {
		return string(pe.Stack)
	}
	return ""
}
