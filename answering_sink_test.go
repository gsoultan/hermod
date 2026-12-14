// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package hermod

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

type plainSink struct{}

func (plainSink) Write(context.Context, Message) error { return nil }
func (plainSink) Ping(context.Context) error           { return nil }
func (plainSink) Close() error                         { return nil }

type answerSink struct{ plainSink }

func (answerSink) AnswerField() string { return "sent" }

func (answerSink) WriteAnswer(context.Context, Message) (map[string]any, error) {
	return map[string]any{"message_id": "m1"}, nil
}

type wrapper struct{ Sink }

func (w wrapper) Unwrap() Sink { return w.Sink }

func TestAnswererOfLooksThroughDecorators(t *testing.T) {
	if _, ok := AnswererOf(plainSink{}); ok {
		t.Fatal("a sink without WriteAnswer was taken for an answering one")
	}
	if _, ok := AnswererOf(wrapper{wrapper{answerSink{}}}); !ok {
		t.Fatal("an answering sink behind two decorators was not found")
	}
	if _, ok := AnswererOf(nil); ok {
		t.Fatal("nil was taken for an answering sink")
	}
}

// An answer is copied into every record a chain carries, and into every
// branch after a fan-out: a push to 10,000 devices must not put 10,000
// deliveries into each copy, nor a large HTTP body into the dead letters.
func TestCapAnswerBoundsListsAndText(t *testing.T) {
	deliveries := make([]any, 250)
	for i := range deliveries {
		deliveries[i] = map[string]any{"target": i}
	}
	long := strings.Repeat("x", MaxAnswerText+10)
	got := CapAnswer(map[string]any{
		"deliveries": deliveries,
		"body":       long,
		"status":     "sent",
		"nested":     map[string]any{"items": make([]any, 101)},
	})
	if n := len(got["deliveries"].([]any)); n != MaxAnswerItems {
		t.Fatalf("deliveries kept %d items, want %d", n, MaxAnswerItems)
	}
	if got["deliveries_count"] != 250 {
		t.Fatalf("deliveries_count = %v, want 250", got["deliveries_count"])
	}
	if s := got["body"].(string); len(s) != MaxAnswerText {
		t.Fatalf("body kept %d bytes, want %d", len(s), MaxAnswerText)
	}
	if got["status"] != "sent" {
		t.Fatalf("a short value changed: %v", got["status"])
	}
	nested := got["nested"].(map[string]any)
	if n := len(nested["items"].([]any)); n != MaxAnswerItems || nested["items_count"] != 101 {
		t.Fatalf("a nested list was not capped: %d items, count %v", n, nested["items_count"])
	}
}

func TestCapAnswerLeavesSmallAnswersAlone(t *testing.T) {
	in := map[string]any{"id": int64(7), "ids": []any{"a", "b"}}
	got := CapAnswer(in)
	if len(got) != 2 || got["id"] != int64(7) || len(got["ids"].([]any)) != 2 {
		t.Fatalf("a small answer changed: %v", got)
	}
	if _, ok := got["ids_count"]; ok {
		t.Fatal("a count was added to a list under the cap")
	}
}

func TestCapAnswerCutsTextOnARuneBoundary(t *testing.T) {
	s := strings.Repeat("é", MaxAnswerText) // two bytes each
	got := CapAnswer(map[string]any{"t": s})["t"].(string)
	if len(got) > MaxAnswerText || !strings.HasSuffix(got, "é") {
		t.Fatalf("text was cut mid-rune or over the cap: len %d", len(got))
	}
}

func TestAnswerFieldOfFallsBackToAnswer(t *testing.T) {
	if got := AnswerFieldOf(answerSink{}); got != "sent" {
		t.Errorf("AnswerFieldOf(answering) = %q, want sent", got)
	}
	if got := AnswerFieldOf(nil); got != DefaultAnswerField {
		t.Errorf("AnswerFieldOf(nil) = %q, want %q", got, DefaultAnswerField)
	}
}

// A Telegram bot token travels in the URL path, and the HTTP client quotes the
// URL in every error it returns. Passed on as written, a failed send would
// copy the token into whatever the Failed output writes to.
func TestFailureAnswerKeepsCredentialsInURLsOut(t *testing.T) {
	err := fmt.Errorf("send: %w", &url.Error{Op: "Post", URL: "https://api.telegram.org/bot123:SECRET/sendMessage", Err: errors.New("i/o timeout")})
	a := FailureAnswer(err, 3)
	if text := a["error"].(string); strings.Contains(text, "SECRET") || !strings.Contains(text, "https://api.telegram.org") {
		t.Errorf("error text %q; want the host without the path", text)
	}
	if a["attempts"] != 3 {
		t.Errorf("attempts = %v", a["attempts"])
	}
}

func TestFailureCodeNamesTheKindOfFailure(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("bad template: %w", ErrPermanent), "refused"},
		{fmt.Errorf("429: %w", ErrBusy), "busy"},
		{context.DeadlineExceeded, "timeout"},
		{errors.New("connection reset"), "failed"},
	} {
		if got := FailureCode(tc.err); got != tc.want {
			t.Errorf("FailureCode(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}
