// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package message

import (
	"encoding/json"
	"reflect"
	"testing"
)

// A body that cannot be JSON used to go through json.Unmarshal anyway. The
// parse fails, and encoding/json builds and formats a syntax error -- about
// nine allocations -- that decodePayloadFields throws away before keeping the
// body as text. For a text, CSV, file or plain-queue source that is every
// message: a third of everything the engine allocated per message.
//
// What is left is inherent, four allocations: the map and its one slot, the
// string that owns a copy of the body, and boxing that string into an any.
func TestABodyThatCannotBeJSONIsNotParsed(t *testing.T) {
	bodies := map[string][]byte{
		"text":      []byte("abcdefghijklmnopqrstuvwxyz"),
		"csv":       []byte("alice,bob,carol"),
		"padded":    []byte("  \tplain words"),
		"bom":       []byte("\xef\xbb\xbf{\"a\":1}"),
		"non-ascii": []byte("é accented"),
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			got := testing.AllocsPerRun(200, func() { _ = decodePayloadFields(body) })
			if got > 4 {
				t.Errorf("%.0f allocations to decode a body that cannot be JSON; want at most 4 (the map, its slot, the string and its box). The JSON parse is running and building an error nobody reads.", got)
			}
		})
	}
}

// The guard must only ever skip a parse that would have failed. The oracle is
// the decoder as it was before the guard, kept verbatim; the two must agree on
// every input, JSON or not.
func TestDecodePayloadFieldsMatchesTheUnguardedDecoder(t *testing.T) {
	for _, body := range decodeParityCorpus {
		assertDecodeParity(t, []byte(body))
	}
}

func FuzzDecodePayloadFieldsMatchesTheUnguardedDecoder(f *testing.F) {
	for _, body := range decodeParityCorpus {
		f.Add([]byte(body))
	}
	f.Fuzz(func(t *testing.T, body []byte) { assertDecodeParity(t, body) })
}

var decodeParityCorpus = []string{
	"", " ", "abc", "nope", "null", "true", "false", "tru", "-", "-1", "0", "42", " 42 ", "1e999",
	"\"text\"", "\"a\xffb\"", "[1,2,3]", "[1,2,]", "{\"a\":1}", "{\"a\":1,}", "{\"a\":1,\"a\":2}",
	"\xef\xbb\xbf{\"a\":1}", "\t\n{\"a\":[1,{\"b\":null}]}", "{", "}", "]", "+1", ".5", "NaN",
	"alice,bob", "é", "\x00", "nul", "n", "t", "f", "{\"a\":}",
}

func assertDecodeParity(t *testing.T, body []byte) {
	t.Helper()
	want := unguardedDecodePayloadFields(body)
	got := decodePayloadFields(body)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("decodePayloadFields(%q) = %#v, the unguarded decoder gave %#v", body, got, want)
	}
}

// unguardedDecodePayloadFields is decodePayloadFields before the cannot-be-JSON
// guard, verbatim. It is the oracle for the parity tests above.
func unguardedDecodePayloadFields(payload []byte) map[string]any {
	if len(payload) == 0 {
		return nil
	}
	if canBeJSONObject(payload) {
		var obj map[string]any
		if err := json.Unmarshal(payload, &obj); err == nil {
			return obj
		}
		if fixed := TryFixJSON(payload); fixed != nil {
			if err := json.Unmarshal(fixed, &obj); err == nil {
				return obj
			}
		}
	}
	var value any
	if err := json.Unmarshal(payload, &value); err == nil {
		return map[string]any{NonObjectPayloadKey: value}
	}
	return map[string]any{NonObjectPayloadKey: string(payload)}
}
