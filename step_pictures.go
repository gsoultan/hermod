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
	"slices"
)

// Picture is what a step saw on a screen at one moment.
type Picture struct {
	// Label says what the step had just done.
	Label string `json:"label" bson:"label"`
	// Image is the picture itself, as a data: URL.
	Image string `json:"image" bson:"image"`
}

// What one step may keep. Pictures are large and a trace is read whole, so the
// oldest go first: how a run ended says more than how it began.
const (
	MaxStepPictures     = 20
	maxStepPictureBytes = 2 << 20
)

// KeepsStepPictures reports whether anything will keep a picture of the step
// running on ctx. Taking one costs time, so a step asks first.
func KeepsStepPictures(ctx context.Context) bool {
	_, ok := ctx.Value(stepWaitKey{}).(*stepWaitSlot)
	return ok
}

// AddStepPicture keeps p with the step running on ctx (see WithStepWait).
// Without a slot it does nothing.
func AddStepPicture(ctx context.Context, p Picture) {
	slot, ok := ctx.Value(stepWaitKey{}).(*stepWaitSlot)
	if !ok || len(p.Image) > maxStepPictureBytes {
		return
	}
	slot.mu.Lock()
	defer slot.mu.Unlock()
	slot.pictures = append(slot.pictures, p)
	size := 0
	for _, q := range slot.pictures {
		size += len(q.Image)
	}
	for len(slot.pictures) > MaxStepPictures || size > maxStepPictureBytes {
		size -= len(slot.pictures[0].Image)
		slot.pictures = slices.Delete(slot.pictures, 0, 1)
	}
}

// StepPicturesFrom returns what the step running on ctx saw, oldest first.
func StepPicturesFrom(ctx context.Context) []Picture {
	slot, ok := ctx.Value(stepWaitKey{}).(*stepWaitSlot)
	if !ok {
		return nil
	}
	slot.mu.Lock()
	defer slot.mu.Unlock()
	return slices.Clone(slot.pictures)
}
