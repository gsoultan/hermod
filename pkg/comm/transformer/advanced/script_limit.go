// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package advanced

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// scriptRunLimit bounds one run of a Lua script or WASM module for one record.
//
// Scripts used to ignore the context, so one that never finished (a loop whose
// exit was never reached) held its workflow forever: stopping the workflow
// did not end it, nothing failed, and nobody was told. No per-record script
// legitimately runs this long; one that does fails the record with an error
// that says so, which the workflow's error handling then sees.
var scriptRunLimit = 30 * time.Second

// errScriptTimeout is wrapped by the error of a script stopped at the limit.
var errScriptTimeout = errors.New("did not finish")

// scriptContext bounds a script run by the limit, on top of the workflow's
// own context.
func scriptContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, scriptRunLimit, fmt.Errorf("%w within %s", errScriptTimeout, scriptRunLimit))
}

// scriptStopped says why a run was cut short: the limit, or the workflow
// stopping. It returns nil while ctx is still live.
func scriptStopped(ctx context.Context, kind string) error {
	if ctx.Err() == nil {
		return nil
	}
	return fmt.Errorf("%s %w", kind, context.Cause(ctx))
}
