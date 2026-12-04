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
	"sync"
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/comm/transformer"
)

// The sampling transformer is one instance for every workflow, and it drew
// from a *math/rand.Rand, which is not safe for concurrent use. Two workflows
// sampling at once raced on the generator's state; under load that state can
// be corrupted, and math/rand then panics with an index out of range, which
// fails the record. Run under -race, this test caught the race.
func TestSamplingIsSafeAcrossConcurrentWorkflows(t *testing.T) {
	tr, ok := transformer.Get("sampling")
	if !ok {
		t.Fatal("sampling is not registered")
	}
	config := map[string]any{"type": "percentage", "percentage": 50.0}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 500 {
				msg := message.AcquireMessage()
				msg.SetData("id", 1)
				if _, err := tr.Transform(t.Context(), msg, config); err != nil {
					t.Errorf("Transform: %v", err)
					return
				}
			}
		})
	}
	wg.Wait()
}
