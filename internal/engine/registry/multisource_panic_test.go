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
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
)

// readPanicSource panics on every Read, as a connector with a bug would.
type readPanicSource struct{}

func (readPanicSource) Read(context.Context) (hermod.Message, error) {
	panic("connector bug")
}
func (readPanicSource) Ack(context.Context, hermod.Message) error { return nil }
func (readPanicSource) Ping(context.Context) error                { return nil }
func (readPanicSource) Close() error                              { return nil }

// A multi-source workflow reads each source on a goroutine of its own, outside
// the engine's recover. A source whose Read panicked therefore crashed the
// whole Hermod process, taking every workflow down with the one that had the
// faulty source. The panic is now that source's read error: it backs off like
// any failing source, and its siblings keep running.
func TestMultiSourceSourcePanicIsAReadError(t *testing.T) {
	healthy := &isoSource{name: "healthy", limit: 1}
	ms := newIsoMultiSource(healthy)
	ms.sources = append(ms.sources, &subSource{nodeID: "node-bad", sourceID: "src-bad", source: readPanicSource{}})
	defer ms.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	var sawPanicErr, sawMsg bool
	for !sawPanicErr || !sawMsg {
		msg, err := ms.Read(ctx)
		if ctx.Err() != nil {
			t.Fatalf("timed out: panic error seen=%v, healthy message seen=%v", sawPanicErr, sawMsg)
		}
		if err != nil {
			if !strings.Contains(err.Error(), "panic") {
				t.Fatalf("read error %q, want one naming the panic", err)
			}
			sawPanicErr = true
		}
		if msg != nil {
			sawMsg = true
		}
	}
}
