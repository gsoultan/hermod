// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package factory

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// panmailFormGlob is every file the editor's panmail form is made of: the
// shared part and one per channel. A new file must match it, or this test
// cannot see the keys it writes.
const panmailFormGlob = "../../ui/src/components/workflow/Sink/Panmail*.tsx"

var (
	panmailUpdateConfigRE = regexp.MustCompile(`updateConfig\(\s*'([a-z0-9_]+)'`)
	panmailReadRE         = regexp.MustCompile(`(?:Config|c|cfg)\["([a-z0-9_]+)"\]|split\("([a-z0-9_]+)"\)|"(whatsapp_header_[a-z]+)"`)
)

// TestPanmailFormMatchesTheKeysTheFactoryReads fails in both directions: a
// form field the factory never reads is a setting the operator fills in and
// nothing happens; a key the factory reads that no field writes is a part of
// the sink the UI cannot reach. The panmail keys are spread over the factory
// case, panmailChannelConfig and the idempotency store, so all three are read.
func TestPanmailFormMatchesTheKeysTheFactoryReads(t *testing.T) {
	files, err := filepath.Glob(panmailFormGlob)
	if err != nil || len(files) == 0 {
		t.Fatalf("no file matches %s (%v); has the panmail form moved?", panmailFormGlob, err)
	}
	written := map[string]bool{}
	for _, file := range files {
		src, err := os.ReadFile(filepath.Clean(file))
		if err != nil {
			t.Fatalf("reading %s: %v", file, err)
		}
		for _, m := range panmailUpdateConfigRE.FindAllStringSubmatch(string(src), -1) {
			written[m[1]] = true
		}
	}

	factorySrc, err := os.ReadFile("factory.go")
	if err != nil {
		t.Fatalf("reading factory.go: %v", err)
	}
	start := strings.Index(string(factorySrc), `case "panmail":`)
	end := -1
	if start >= 0 {
		end = strings.Index(string(factorySrc[start:]), `case "metis":`)
	}
	if start < 0 || end < 0 {
		t.Fatal(`cannot find the factory's panmail case; has it moved?`)
	}
	channelSrc, err := os.ReadFile("panmail_channels.go")
	if err != nil {
		t.Fatalf("reading panmail_channels.go: %v", err)
	}
	read := map[string]bool{
		// newSinkIdempotencyStore and startIdempotencyTTLSweep read these.
		"idempotency_namespace": true, "idempotency_dsn": true,
	}
	for _, src := range []string{string(factorySrc[start : start+end]), string(channelSrc)} {
		for _, m := range panmailReadRE.FindAllStringSubmatch(src, -1) {
			for _, key := range m[1:] {
				if key != "" {
					read[key] = true
				}
			}
		}
	}

	for key := range written {
		if !read[key] {
			t.Errorf("the form writes %q, which the factory does not read", key)
		}
	}
	for key := range read {
		if !written[key] {
			t.Errorf("the factory reads %q, which no field of the form writes", key)
		}
	}
}
