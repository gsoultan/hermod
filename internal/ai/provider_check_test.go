// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package ai

import (
	"context"
	"errors"
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
)

// A workflow's data is not sent to the server-wide provider when its vhost
// does not allow it; the answer comes from the heuristics instead.
func TestAProviderAVHostForbidsIsNotCalled(t *testing.T) {
	s := &SelfHealingService{logger: telemetry.NewDefaultLogger(), apiKey: "k", model: "m"}
	var asked []string
	s.SetProviderCheck(func(_ context.Context, workflowID, kind string) error {
		asked = append(asked, workflowID+" "+kind)
		return errors.New("refused")
	})
	if sug, err := s.AnalyzeError(t.Context(), "w1", "n", "boom", map[string]any{"a": 1}); err != nil || sug == nil {
		t.Fatalf("AnalyzeError = %v, %v", sug, err)
	}
	if _, err := s.AnalyzeSchemaChange(t.Context(), nil, nil, "w2"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AnalyzeWorkflow(t.Context(), storage.Workflow{ID: "w3"}); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 3 || asked[0] != "w1 openai" || asked[1] != "w2 openai" || asked[2] != "w3 openai" {
		t.Fatalf("asked about %v", asked)
	}
}
