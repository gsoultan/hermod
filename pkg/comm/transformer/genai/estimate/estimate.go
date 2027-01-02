// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package estimate sizes an AI node's model call without making it.
//
// The node itself builds the request, from the same message and settings as a
// real run, so the size is of the call that would be made and not of a second
// guess at it. In a context from Capture the node stops at the point of
// calling, and returns ErrCaptured.
package estimate

import (
	"context"
	"errors"
)

// ErrCaptured is what a node returns instead of an answer when its call was
// only being sized.
var ErrCaptured = errors.New("the call was sized, not made")

// ErrUnsupported is returned for a node that cannot be sized.
var ErrUnsupported = errors.New("only an AI node that makes one call can be estimated")

// Call is the size of a call that was not made.
type Call struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// InputTokens is a guess from the request's text; see llm.EstimateTokens.
	InputTokens int64 `json:"input_tokens"`
	// MaxOutputTokens is the cap the request sets on the answer, 0 for an
	// embedding, which has none.
	MaxOutputTokens int64 `json:"max_output_tokens"`
	// Cached says the answer cache holds this very answer, so a run would
	// make no call.
	Cached bool `json:"cached"`
}

type captureKey struct{}

// Capture returns a context in which AI nodes size their call instead of
// making it, and where the size is put.
func Capture(ctx context.Context) (context.Context, *Call) {
	c := new(Call)
	return context.WithValue(ctx, captureKey{}, c), c
}

// From returns where to put the size of the call ctx only wants sized, or nil
// when the call is to be made.
func From(ctx context.Context) *Call {
	c, _ := ctx.Value(captureKey{}).(*Call)
	return c
}
