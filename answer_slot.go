// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package hermod

import (
	"context"
	"sync"
)

type answerSlotKey struct{}

// AnswerSlot collects what a sink's write learned about the destination's
// answer, deep inside the write, for WriteReporting to return. A write on a
// context without one reports nothing: AnswerTo is nil there, and every
// method of a nil slot does nothing. It is safe for concurrent use, as a
// batch write may report from several goroutines.
type AnswerSlot struct {
	mu     sync.Mutex
	fields map[string]any
}

// AnswerTo is the slot the writes made on ctx report to, or nil.
func AnswerTo(ctx context.Context) *AnswerSlot {
	slot, _ := ctx.Value(answerSlotKey{}).(*AnswerSlot)
	return slot
}

// Set records key's value; a later write of the same key wins.
func (a *AnswerSlot) Set(key string, value any) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.fields == nil {
		a.fields = make(map[string]any, 4)
	}
	a.fields[key] = value
}

// Add adds n to the count under key.
func (a *AnswerSlot) Add(key string, n int64) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.fields == nil {
		a.fields = make(map[string]any, 4)
	}
	prev, _ := a.fields[key].(int64)
	a.fields[key] = prev + n
}

// WriteReporting runs write on a context with a slot and returns what the
// write reported to it: the WriteAnswer of a sink whose answer is learned
// inside its Write. Nil when it reported nothing.
func WriteReporting(ctx context.Context, msg Message, write func(context.Context, Message) error) (map[string]any, error) {
	slot := &AnswerSlot{}
	if err := write(context.WithValue(ctx, answerSlotKey{}, slot), msg); err != nil {
		return nil, err
	}
	slot.mu.Lock()
	defer slot.mu.Unlock()
	return slot.fields, nil
}
