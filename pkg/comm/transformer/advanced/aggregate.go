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
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gsoultan/hermod/pkg/comm/transformer"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
)

func init() {
	transformer.Register("aggregate", &AggregateTransformer{})
}

// aggState represents the current state of an aggregation window.
type aggState struct {
	mu        sync.Mutex `json:"-"`
	Count     float64    `json:"count"`
	Sum       float64    `json:"sum"`
	Min       float64    `json:"min"`
	Max       float64    `json:"max"`
	Last      time.Time  `json:"last"`
	Start     time.Time  `json:"start"`
	IsSession bool       `json:"is_session"`

	// expires is when the window can take no more messages: the end of a
	// tumbling or sliding window, or a session's last message plus its gap.
	// Zero means never (a running total with no window).
	expires time.Time
	// owner is the "workflow:node:" prefix of the state's key, so a sweep
	// deletes from a state store only what belongs to the node it runs for.
	owner string
	// persisted is whether the state is also kept in its node's state store.
	persisted bool
	// dead is set, under mu, when a sweep has removed the state from the map.
	// A Transform that loaded it just before must not count into it.
	dead bool
}

type AggregateTransformer struct {
	states sync.Map // map[string]*aggState

	// lastSweep is when, in UnixNano, closed windows were last dropped.
	lastSweep atomic.Int64
	// now is time.Now unless a test sets a clock.
	now func() time.Time
}

// aggSweepInterval bounds how often closed windows are looked for. A sweep
// walks every state, so it runs at most this often, and at most once a window.
const aggSweepInterval = time.Minute

func (t *AggregateTransformer) clock() time.Time {
	if t.now != nil {
		return t.now()
	}
	return time.Now()
}

// liveState returns the state for key, never one a sweep has just removed.
// It is returned locked.
func (t *AggregateTransformer) liveState(key string, now time.Time) *aggState {
	for {
		actual, _ := t.states.LoadOrStore(key, &aggState{Start: now})
		state, ok := actual.(*aggState)
		if !ok {
			t.states.Delete(key)
			continue
		}
		state.mu.Lock()
		if !state.dead {
			return state
		}
		state.mu.Unlock()
	}
}

// sweep drops the states of windows that have closed. Before, nothing ever
// removed one: every tumbling and sliding window, and every session, stayed in
// memory, and in the state store when persistent, for as long as Hermod ran.
// The transformer is shared by every workflow, so states are dropped from
// memory whoever owns them, but deleted from store only for owner, the node
// whose store it is; another node's persisted state is left for that node.
func (t *AggregateTransformer) sweep(ctx context.Context, now time.Time, every time.Duration, owner string, store hermod.StateStore) {
	last := t.lastSweep.Load()
	if now.UnixNano()-last < int64(every) || !t.lastSweep.CompareAndSwap(last, now.UnixNano()) {
		return
	}
	var gone []string
	t.states.Range(func(k, v any) bool {
		key, kok := k.(string)
		state, vok := v.(*aggState)
		if !kok || !vok {
			return true
		}
		state.mu.Lock()
		defer state.mu.Unlock()
		if state.expires.IsZero() || !now.After(state.expires) {
			return true
		}
		if state.persisted && state.owner != owner {
			return true
		}
		state.dead = true
		t.states.Delete(key)
		if state.persisted && store != nil {
			gone = append(gone, key)
		}
		return true
	})
	for _, key := range gone {
		_ = store.Delete(ctx, "agg:"+key)
	}
}

// loadSaved reads the persisted state for key. A state saved before totals
// were kept per workflow is under the same key with an empty workflow
// (":node:field:group"); when key has none yet, that one is read instead, so
// the workflow goes on from it. The old entry is left in place: copies of a
// workflow all shared it, and each copy carries it over in turn.
func loadSaved(ctx context.Context, store hermod.StateStore, key, workflowID string) []byte {
	if data, err := store.Get(ctx, "agg:"+key); err == nil && data != nil {
		return data
	}
	if workflowID == "" {
		return nil
	}
	data, err := store.Get(ctx, "agg:"+key[len(workflowID):])
	if err != nil {
		return nil
	}
	return data
}

func (t *AggregateTransformer) Prepare(config map[string]any) (map[string]any, error) {
	windowStr, _ := config["window"].(string)
	if windowStr != "" {
		if d, err := time.ParseDuration(windowStr); err == nil {
			config["_parsed_window"] = d
		}
	}
	slideStr, _ := config["slide"].(string)
	if slideStr != "" {
		if d, err := time.ParseDuration(slideStr); err == nil {
			config["_parsed_slide"] = d
		}
	}
	return config, nil
}

func (t *AggregateTransformer) Transform(ctx context.Context, msg hermod.Message, config map[string]any) (hermod.Message, error) {
	if msg == nil {
		return nil, nil
	}

	field, _ := config["field"].(string)
	groupBy, _ := config["groupBy"].(string)
	aggType, _ := config["type"].(string)          // "sum", "count", "avg"
	windowType, _ := config["windowType"].(string) // "tumbling", "sliding", "session" (default)
	persistent := evaluator.ToBool(config["persistent"])

	var window time.Duration
	if d, ok := config["_parsed_window"].(time.Duration); ok {
		window = d
	} else {
		windowStr, _ := config["window"].(string)
		if windowStr != "" {
			window, _ = time.ParseDuration(windowStr)
		}
	}

	// Settled before any state is touched: a call with no target field is a
	// fault in the node, and a message refused for it must not be counted.
	// The default name is only built when there is no target: this runs for
	// every message, and the concatenation is an allocation.
	targetField, _ := config["targetField"].(string)
	if targetField == "" {
		var err error
		if targetField, err = evaluator.OutputField(field, "", "_"+aggType); err != nil {
			return msg, err
		}
	}

	valRaw := evaluator.EvaluateField(msg, field)
	val, _ := evaluator.ToFloat64(valRaw)

	groupVal := ""
	if groupBy != "" {
		groupVal = fmt.Sprintf("%v", evaluator.EvaluateField(msg, groupBy))
	}

	// The workflow comes from the message, where the engine's router stamps
	// it; the transformation node puts only the node ID in the context. Node
	// IDs survive duplicating or promoting a workflow, so without the
	// workflow every copy would add into one total.
	workflowID, _ := hermod.MetadataValue(msg, "_hermod_workflow_id")
	if workflowID == "" {
		workflowID, _ = ctx.Value(hermod.WorkflowIDKey).(string)
	}
	nodeID, _ := ctx.Value(hermod.NodeIDKey).(string)

	now := t.clock()
	stateKey := ""
	var stateKeys []string
	// expiries[i] is when stateKeys[i]'s window closes; zero for a session,
	// whose expiry moves with each message.
	var expiries []time.Time

	if windowType == "tumbling" && window > 0 {
		start := now.Truncate(window)
		windowStart := start.Unix()
		stateKey = fmt.Sprintf("%s:%s:%s:%s:t:%d", workflowID, nodeID, field, groupVal, windowStart)
		stateKeys = append(stateKeys, stateKey)
		expiries = append(expiries, start.Add(window))
	} else if windowType == "sliding" && window > 0 {
		var slide time.Duration
		if d, ok := config["_parsed_slide"].(time.Duration); ok {
			slide = d
		} else {
			slideStr, _ := config["slide"].(string)
			slide = window / 2
			if slideStr != "" {
				if s, err := time.ParseDuration(slideStr); err == nil && s > 0 {
					slide = s
				}
			}
		}
		// A message belongs to multiple sliding windows.
		// We update all windows that cover 'now'.
		firstIndex := now.Add(-window).UnixNano()/slide.Nanoseconds() + 1
		lastIndex := now.UnixNano() / slide.Nanoseconds()

		for i := firstIndex; i <= lastIndex; i++ {
			sKey := fmt.Sprintf("%s:%s:%s:%s:s:%d", workflowID, nodeID, field, groupVal, i)
			stateKeys = append(stateKeys, sKey)
			// Window i covers now while i*slide is within the last window.
			expiries = append(expiries, time.Unix(0, i*slide.Nanoseconds()).Add(window))
		}
		// For the current message's return value, we'll use the most recent window
		stateKey = stateKeys[len(stateKeys)-1]
	} else {
		stateKey = fmt.Sprintf("%s:%s:%s:%s", workflowID, nodeID, field, groupVal)
		stateKeys = append(stateKeys, stateKey)
		expiries = append(expiries, time.Time{})
	}
	owner := workflowID + ":" + nodeID + ":"

	var store hermod.StateStore
	if s, ok := ctx.Value(hermod.StateStoreKey).(hermod.StateStore); ok {
		store = s
	}

	var currentState *aggState
	for k, sKey := range stateKeys {
		state := t.liveState(sKey, now)
		state.owner = owner
		state.persisted = persistent && store != nil

		// If persistent and newly created (Count == 0), try to load from store
		if state.Count == 0 && persistent && store != nil {
			if data := loadSaved(ctx, store, sKey, workflowID); data != nil {
				_ = json.Unmarshal(data, state)
			}
		}

		if (windowType == "" || windowType == "session") && window > 0 && state.Count > 0 && time.Since(state.Last) > window {
			state.Count = 0
			state.Sum = 0
			state.Min = 0
			state.Max = 0
			state.Start = now
		}

		if state.Count == 0 {
			state.Min = val
			state.Max = val
		} else {
			if val < state.Min {
				state.Min = val
			}
			if val > state.Max {
				state.Max = val
			}
		}

		state.Count++
		state.Sum += val
		state.Last = now
		state.expires = expiries[k]
		if state.expires.IsZero() && window > 0 && (windowType == "" || windowType == "session") {
			state.expires = now.Add(window)
		}

		if sKey == stateKey {
			currentState = &aggState{
				Count: state.Count,
				Sum:   state.Sum,
				Min:   state.Min,
				Max:   state.Max,
			}
		}

		if persistent && store != nil {
			data, _ := json.Marshal(state)
			// Unlock BEFORE I/O if possible, but we need to keep state consistent.
			// Actually, we can copy the data and unlock.
			state.mu.Unlock()
			_ = store.Set(ctx, "agg:"+sKey, data)
		} else {
			state.mu.Unlock()
		}
	}

	t.sweep(ctx, now, min(max(window, time.Second), aggSweepInterval), owner, store)

	currentSum := currentState.Sum
	currentCount := currentState.Count
	currentMin := currentState.Min
	currentMax := currentState.Max

	switch aggType {
	case "sum":
		msg.SetData(targetField, currentSum)
	case "count":
		msg.SetData(targetField, currentCount)
	case "avg":
		if currentCount > 0 {
			msg.SetData(targetField, currentSum/currentCount)
		} else {
			msg.SetData(targetField, 0)
		}
	case "min":
		msg.SetData(targetField, currentMin)
	case "max":
		msg.SetData(targetField, currentMax)
	}

	return msg, nil
}
