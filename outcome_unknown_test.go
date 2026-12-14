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
	"errors"
	"testing"
)

// A send that may have been delivered is not retried (it is permanent) and a
// workflow can tell it apart from a refusal.
func TestOutcomeUnknownIsPermanentAndSaysSo(t *testing.T) {
	cause := errors.New("read: connection reset by peer")
	err := OutcomeUnknown(cause)
	if !errors.Is(err, ErrPermanent) || !errors.Is(err, ErrOutcomeUnknown) || !errors.Is(err, cause) {
		t.Fatalf("err = %v", err)
	}
	if got := FailureCode(err); got != "unknown" {
		t.Errorf("FailureCode = %q, want unknown", got)
	}
	if FailureCode(ErrPermanent) != "refused" {
		t.Error("a plain refusal changed code")
	}
	if OutcomeUnknown(nil) != nil {
		t.Error("OutcomeUnknown(nil) is not nil")
	}
}
