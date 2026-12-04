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

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// A connector's own goroutine is outside every recover the engine has: a
// panic there used to end the whole process, and every workflow on it, over
// one bad record in one of them. Recover turns it into an error the
// connector's owner can hand to its workflow instead.
func TestRecoverTurnsAPanicIntoAnError(t *testing.T) {
	var got error
	var wg sync.WaitGroup
	wg.Go(func() {
		defer Recover("test reader", func(err error) { got = err })
		panic("bad record")
	})
	wg.Wait()

	if !IsPanic(got) {
		t.Fatalf("got %v, want a panic error", got)
	}
	var pe *PanicError
	if !errors.As(got, &pe) {
		t.Fatal("the error is not a *PanicError")
	}
	if !strings.Contains(got.Error(), "test reader") || !strings.Contains(got.Error(), "bad record") {
		t.Errorf("error %q does not say where or what", got)
	}
	if !strings.Contains(string(pe.Stack), "guard_test.go") {
		t.Error("the stack does not reach the panicking line")
	}
}

func TestRecoverReportsNothingWithoutAPanic(t *testing.T) {
	called := false
	func() {
		defer Recover("quiet", func(error) { called = true })
	}()
	if called {
		t.Error("report was called with no panic")
	}
}

func TestIsPanicSeesThroughWrapping(t *testing.T) {
	err := fmt.Errorf("source read: %w", &PanicError{Where: "x", Value: "y"})
	if !IsPanic(err) {
		t.Error("a wrapped panic error was not recognised")
	}
	if IsPanic(errors.New("connection refused")) {
		t.Error("an ordinary error was taken for a panic")
	}
}

func TestFaultKeepsTheFirstErrorAndSignals(t *testing.T) {
	var f Fault
	select {
	case <-f.Done():
		t.Fatal("a fresh fault is already done")
	default:
	}
	if f.Err() != nil {
		t.Fatal("a fresh fault has an error")
	}
	first := errors.New("first")
	f.Set(first)
	f.Set(errors.New("second"))
	select {
	case <-f.Done():
	default:
		t.Fatal("Done did not fire after Set")
	}
	if !errors.Is(f.Err(), first) {
		t.Errorf("Err = %v, want the first error", f.Err())
	}
}
