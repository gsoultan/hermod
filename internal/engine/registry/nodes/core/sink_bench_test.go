// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package core

import (
	"testing"

	"github.com/gsoultan/hermod"
	msgpkg "github.com/gsoultan/hermod/pkg/comm/message"
)

// The paths a workflow without sink chaining takes through a sink node. Sink
// chaining must add no allocation to either: a node that is a pass-through for
// the engine's writers, and a sequential sink with nothing after it.
func BenchmarkSinkExecutorUnchained(b *testing.B) {
	for _, tc := range []struct {
		name       string
		sequential bool
	}{{"pass-through", false}, {"sequential", true}} {
		b.Run(tc.name, func(b *testing.B) {
			ctx := &sinkCtx{sink: &countingSink{}, found: true}
			node := sinkNode(tc.sequential)
			msg := msgpkg.AcquireMessage()
			msg.SetID("m-1")
			msg.SetData("id", 1)
			defer msgpkg.ReleaseMessage(msg)
			exec := &SinkExecutor{}
			var m hermod.Message = msg
			b.ReportAllocs()
			for b.Loop() {
				if _, _, err := exec.Execute(b.Context(), ctx, "wf", node, m); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
