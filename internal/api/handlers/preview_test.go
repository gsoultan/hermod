// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package handlers

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A preview's SQL runs in a transaction bound to the request, and database/sql
// rolls it back when the deadline passes. The nodes go on, so a step after the
// limit can only say why its transaction is gone if the deadline says so: a
// bare "context deadline exceeded" does not name the preview's limit.
func TestWithPreviewDeadlineNamesTheLimit(t *testing.T) {
	old := PreviewTimeout
	PreviewTimeout = time.Millisecond
	t.Cleanup(func() { PreviewTimeout = old })

	r, cancel := WithPreviewDeadline(httptest.NewRequestWithContext(t.Context(), "POST", "/", nil))
	defer cancel()
	<-r.Context().Done()

	if !errors.Is(r.Context().Err(), context.DeadlineExceeded) {
		t.Errorf("Err() = %v, want DeadlineExceeded", r.Context().Err())
	}
	cause := context.Cause(r.Context())
	if !errors.Is(cause, context.DeadlineExceeded) {
		t.Errorf("the cause %v is not a deadline", cause)
	}
	if !strings.Contains(cause.Error(), PreviewTimeout.String()) {
		t.Errorf("the cause %q does not name the %s limit", cause, PreviewTimeout)
	}
}
