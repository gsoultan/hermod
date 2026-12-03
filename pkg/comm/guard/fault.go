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

import "sync"

// Fault holds the first fatal error a connector's background goroutine hit,
// for a Read or Write that has no error channel to receive it on. The zero
// value is ready to use.
type Fault struct {
	mu   sync.Mutex
	err  error
	done chan struct{}
}

// Set records err if no error is recorded yet, and fires Done.
func (f *Fault) Set(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil || err == nil {
		return
	}
	f.err = err
	close(f.channel())
}

// Done is closed once an error is recorded.
func (f *Fault) Done() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.channel()
}

// Err returns the recorded error, or nil.
func (f *Fault) Err() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

func (f *Fault) channel() chan struct{} {
	if f.done == nil {
		f.done = make(chan struct{})
	}
	return f.done
}
