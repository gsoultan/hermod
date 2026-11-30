// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// A node failure that carries a diagnosis parks it with the message, so the
// dead letters page can show what happened and what to do, laid out, instead
// of the error's one long sentence.
func TestDeadLetterNodeFailureKeepsTheDiagnosis(t *testing.T) {
	eng := engineWithRetries(t, 0)
	eng.SetDeadLetterSink(&parkingSink{})
	msg := message.AcquireMessage()
	t.Cleanup(msg.Release)
	msg.SetID("m-1")

	d := &hermod.Diagnosis{Kind: hermod.DiagnosisSlowQuery, Headline: "The lookup's own query was too slow"}
	cause := fmt.Errorf("node: %w", &hermod.Diagnosed{Err: errors.New("db_lookup: slow"), Diagnosis: d})
	if !eng.DeadLetterNodeFailure(t.Context(), "lookup-1", msg, cause) {
		t.Fatal("node failure was not parked")
	}
	raw, _ := hermod.MetadataValue(msg, hermod.DiagnosisMetadataKey)
	var got hermod.Diagnosis
	if err := json.Unmarshal([]byte(raw), &got); err != nil || got.Headline != d.Headline || got.Kind != d.Kind {
		t.Errorf("parked diagnosis = %q (%v), want %+v", raw, err, d)
	}
}

// A failure without one parks none.
func TestDeadLetterNodeFailureWithoutADiagnosisParksNone(t *testing.T) {
	eng := engineWithRetries(t, 0)
	eng.SetDeadLetterSink(&parkingSink{})
	msg := message.AcquireMessage()
	t.Cleanup(msg.Release)
	msg.SetID("m-2")
	if !eng.DeadLetterNodeFailure(t.Context(), "n", msg, errors.New("boom")) {
		t.Fatal("node failure was not parked")
	}
	if v, _ := hermod.MetadataValue(msg, hermod.DiagnosisMetadataKey); v != "" {
		t.Errorf("a failure with no diagnosis parked %q", v)
	}
}
