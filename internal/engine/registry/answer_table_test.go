// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package registry

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/factory"
)

// TestAnswerTableMatchesTheSinks guards the table a preview reads against
// the sinks a run builds. The run asks the sink for its AnswerField; the
// preview builds no sink and reads answerFieldByType. If the two drift, a
// step after the sink reads one field in the preview and another in
// production. Each kind is built with no settings: a kind that cannot be
// built that way is skipped here, and covered by its own package's tests.
func TestAnswerTableMatchesTheSinks(t *testing.T) {
	others := []string{"websocket", "sse", "stdout", "eventstore", "redis_set", "redis", "mqtt", "rabbitmq", "pinecone", "milvus"}
	kinds := append(slices.Sorted(maps.Keys(answerFieldByType)), others...)
	built := 0
	for _, kind := range slices.Compact(kinds) {
		snk := buildBare(t, kind)
		if snk == nil {
			continue
		}
		built++
		if previews := previewsOf(snk); previews != previewedByWrite[kind] {
			t.Errorf("%s: PreviewingSink %v, but previewedByWrite says %v; a preview would "+
				"show samples for a sink that can roll back a real write, or build one that cannot",
				kind, previews, previewedByWrite[kind])
		}
		a, ok := hermod.AnswererOf(snk)
		if !ok {
			continue
		}
		if got, want := a.AnswerField(), answerFieldByType[kind]; got != want {
			t.Errorf("%s answers under %q but the preview table says %q", kind, got, want)
		}
		if _, listed := answerKeysByType[kind]; !listed && kind != "panmail" && kind != "postgres" && kind != "yugabyte" {
			t.Errorf("%s answers but answerKeysByType does not list its keys, so a preview shows none", kind)
		}
	}
	if built < 15 {
		t.Fatalf("built only %d kinds with no settings; the guard is not checking enough", built)
	}
}

// buildBare builds a sink of kind with no settings, or returns nil when that
// fails or takes longer than a constructor that dials nothing would.
func buildBare(t *testing.T, kind string) hermod.Sink {
	t.Helper()
	done := make(chan hermod.Sink, 1)
	go func() {
		snk, err := factory.CreateSink(factory.SinkConfig{ID: "guard", Type: kind, Config: hermod.StringMap{}})
		if err != nil {
			snk = nil
		}
		done <- snk
	}()
	select {
	case snk := <-done:
		if snk != nil {
			t.Cleanup(func() { _ = snk.Close() })
		}
		return snk
	case <-time.After(3 * time.Second):
		t.Logf("%s: no bare build within 3s, skipped", kind)
		return nil
	}
}

// previewsOf reports whether snk, under any decorators, is a PreviewingSink.
func previewsOf(snk hermod.Sink) bool {
	for range 8 {
		if _, ok := snk.(hermod.PreviewingSink); ok {
			return true
		}
		u, ok := snk.(interface{ Unwrap() hermod.Sink })
		if !ok {
			return false
		}
		snk = u.Unwrap()
	}
	return false
}
