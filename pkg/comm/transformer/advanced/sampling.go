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
	"math/rand/v2"
	"strconv"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/transformer"

	"github.com/gsoultan/hermod/pkg/infra/evaluator"
)

func init() {
	transformer.Register("sampling", &SamplingTransformer{})
}

// SamplingTransformer is one instance shared by every workflow, so it draws
// from math/rand/v2's top-level generator, which is safe for concurrent use.
// It used to hold a *math/rand.Rand, which is not, and workflows sampling at
// the same time corrupted it.
type SamplingTransformer struct{}

func (t *SamplingTransformer) Transform(ctx context.Context, msg hermod.Message, config map[string]any) (hermod.Message, error) {
	if msg == nil {
		return nil, nil
	}

	sampleType, _ := config["type"].(string) // "percentage" or "row"

	switch sampleType {
	case "percentage", "":
		percentage, _ := evaluator.ToFloat64(config["percentage"])
		if percentage <= 0 {
			return nil, nil // Filter all
		}
		if percentage >= 100 {
			return msg, nil // Keep all
		}

		if rand.Float64()*100 < percentage { //nolint:gosec // G404: sampling a share of records; nothing relies on it being unpredictable.
			return msg, nil
		}
		return nil, nil
	case "row":
		// Row sampling (every Nth row)
		// This needs state to keep track of row count
		// For now, let's stick to percentage as it's more common in stateless transformations
		// or use a random probability for row-like behavior if N is known.
		// Actually, row sampling in SSIS often means "take first N rows" or "take random N rows".
		// Random N rows is hard without knowing total count.
		// Let's implement "every Nth row" using state store.

		n, _ := evaluator.ToInt64(config["n"])
		if n <= 1 {
			return msg, nil
		}

		workflowID, _ := ctx.Value(hermod.WorkflowIDKey).(string)
		nodeID, _ := ctx.Value(hermod.NodeIDKey).(string)
		stateKey := "sampling:" + workflowID + ":" + nodeID

		var store hermod.StateStore
		if s, ok := ctx.Value(hermod.StateStoreKey).(hermod.StateStore); ok {
			store = s
		}

		if store != nil {
			count := int64(0)
			data, err := store.Get(ctx, stateKey)
			if err == nil && data != nil {
				count, _ = strconv.ParseInt(string(data), 10, 64)
			}
			count++
			_ = store.Set(ctx, stateKey, []byte(strconv.FormatInt(count, 10)))

			if count%n == 0 {
				return msg, nil
			}
			return nil, nil
		}
	}

	return msg, nil
}
