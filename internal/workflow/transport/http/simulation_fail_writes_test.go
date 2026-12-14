// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package http

import (
	"encoding/json"
	"testing"
)

// "Test as failed" in the editor sends fail_writes, and the simulation then
// makes every continuing sink's write fail, so its Failed output is previewed.
func TestTheTestRequestCarriesFailWrites(t *testing.T) {
	var req simulationRequest
	if err := json.Unmarshal([]byte(`{"message":{"a":1},"fail_writes":true}`), &req); err != nil {
		t.Fatal(err)
	}
	in, release := req.input(nil)
	defer release()
	if !in.FailWrites {
		t.Error("fail_writes did not reach the simulation")
	}
}
