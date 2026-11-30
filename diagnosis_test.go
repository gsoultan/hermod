// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package hermod_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/gsoultan/hermod"
)

// A step's error used to be one string, so the Runs tab and the dead letters
// page showed a diagnosed lookup timeout as a 2,600-character sentence that
// joined the verdict, the evidence, five fixes and the cause with colons. The
// diagnosis now travels beside the error, laid out, wherever it is wrapped.
func TestDiagnosisOfFindsTheDiagnosisThroughWrapping(t *testing.T) {
	d := &hermod.Diagnosis{Kind: hermod.DiagnosisSlowQuery, Headline: "The lookup's own query was too slow"}
	err := fmt.Errorf("node n1: %w", &hermod.Diagnosed{Err: fmt.Errorf("lookup: %w", context.DeadlineExceeded), Diagnosis: d})

	if got := hermod.DiagnosisOf(err); got != d {
		t.Fatalf("DiagnosisOf = %+v, want the diagnosis the error carried", got)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Error("the diagnosis hid the cause from errors.Is")
	}
	if err.Error() != "node n1: lookup: context deadline exceeded" {
		t.Errorf("the diagnosis changed the error text: %q", err.Error())
	}
}

func TestDiagnosisOfIsNilWithoutOne(t *testing.T) {
	for _, err := range []error{nil, errors.New("plain"), &hermod.Diagnosed{Err: errors.New("x")}} {
		if d := hermod.DiagnosisOf(err); d != nil {
			t.Errorf("DiagnosisOf(%v) = %+v, want nil", err, d)
		}
	}
}

// A Diagnosed with no error still reads as an error, never as an empty
// string or a panic.
func TestDiagnosedWithoutAnErrorUsesItsHeadline(t *testing.T) {
	var err error = &hermod.Diagnosed{Diagnosis: &hermod.Diagnosis{Headline: "The database did not answer"}}
	if err.Error() != "The database did not answer" {
		t.Errorf("Error() = %q", err.Error())
	}
}
