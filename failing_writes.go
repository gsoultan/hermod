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

import "context"

type failingWritesKey struct{}

// WithFailingWrites marks ctx as a preview in which every write a sink node
// makes inline fails, so the steps on a sink's Failed output can be tried
// before anything really fails. Only a preview sets it; nothing is written
// either way.
func WithFailingWrites(ctx context.Context) context.Context {
	return context.WithValue(ctx, failingWritesKey{}, true)
}

// FailsWrites reports whether ctx is such a preview.
func FailsWrites(ctx context.Context) bool {
	v, _ := ctx.Value(failingWritesKey{}).(bool)
	return v
}

// ErrPreviewFailure is the failure a write is given in such a preview.
var ErrPreviewFailure = errPreviewFailure{}

type errPreviewFailure struct{}

func (errPreviewFailure) Error() string { return "the write was made to fail for this preview" }
