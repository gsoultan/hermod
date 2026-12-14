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
	"net/url"
	"strings"
	"unicode/utf8"
)

// Bounds on what a sink's answer may carry. An answer is copied into the
// record a chain passes on, into every branch after a fan-out, and into a dead
// letter if a later step fails, so it is kept small whatever the destination
// replied.
const (
	// MaxAnswerItems is the most elements a list in an answer keeps. The full
	// length is kept beside it, under the list's key plus "_count".
	MaxAnswerItems = 100
	// MaxAnswerText is the most bytes a string in an answer keeps.
	MaxAnswerText = 4096
)

// AnsweringSink is an optional interface for a sink that can say what its
// destination answered: a message id, the row it wrote, an offset.
//
// WriteAnswer does exactly what Write does, and on success also returns the
// answer. It must not change msg: the caller adds the answer to the record
// itself, under the field the workflow names. A sink that has nothing to say
// returns a nil map.
//
// Only a sink node that continues after its write and names an answer field
// calls it. Every other write goes through Write, so a sink pays nothing for
// supporting this.
//
// AnswerField is the field the answer goes under when the workflow names
// none: "sent" for a sink that sends a message, "row" for one that writes a
// row.
type AnsweringSink interface {
	Sink
	WriteAnswer(ctx context.Context, msg Message) (map[string]any, error)
	AnswerField() string
}

// WriteWithAnswer writes msg to s once. With wantAnswer set and a sink that
// gives answers, it returns the answer, capped; otherwise it calls Write.
func WriteWithAnswer(ctx context.Context, s Sink, msg Message, wantAnswer bool) (map[string]any, error) {
	if a, ok := AnswererOf(s); ok && wantAnswer {
		answer, err := a.WriteAnswer(ctx, msg)
		if err != nil {
			return nil, err
		}
		return CapAnswer(answer), nil
	}
	return nil, s.Write(ctx, msg)
}

// DefaultAnswerField is where the answer of a sink with no name of its own
// goes.
const DefaultAnswerField = "answer"

// AnswerFieldOf is the field s's answer goes under when the workflow names
// none.
func AnswerFieldOf(s Sink) string {
	if a, ok := AnswererOf(s); ok {
		if f := a.AnswerField(); f != "" {
			return f
		}
	}
	return DefaultAnswerField
}

// FailureAnswer is what a failed write passes on to the steps on its Failed
// output: the error, a short code to branch on, and how many attempts were
// made. The error text has any URL cut to its host, since a client error
// quotes the URL it called and some providers put the credential in the path.
func FailureAnswer(err error, attempts int) map[string]any {
	return map[string]any{
		"error":      capText(SafeErrorText(err)),
		"error_code": FailureCode(err),
		"attempts":   attempts,
	}
}

// FailureCode classifies err for a workflow to branch on: unknown (it may
// have been delivered, see ErrOutcomeUnknown), refused (another attempt gets
// the same answer), busy, timeout, or failed.
func FailureCode(err error) string {
	switch {
	case errors.Is(err, ErrOutcomeUnknown):
		return "unknown"
	case errors.Is(err, ErrPermanent):
		return "refused"
	case errors.Is(err, ErrBusy):
		return "busy"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}
	var ne interface{ Timeout() bool }
	if errors.As(err, &ne) && ne.Timeout() {
		return "timeout"
	}
	return "failed"
}

// SafeErrorText is err's text with every URL it quotes cut to scheme and host.
func SafeErrorText(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	var ue *url.Error
	if errors.As(err, &ue) && ue.URL != "" {
		text = strings.ReplaceAll(text, ue.URL, urlHost(ue.URL))
	}
	return text
}

func urlHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "[url]"
	}
	return u.Scheme + "://" + u.Host
}

// AnswererOf finds the AnsweringSink behind s, looking through decorators that
// expose the sink they wrap with Unwrap.
func AnswererOf(s Sink) (AnsweringSink, bool) {
	for depth := 0; s != nil && depth < 8; depth++ {
		if a, ok := s.(AnsweringSink); ok {
			return a, true
		}
		u, ok := s.(interface{ Unwrap() Sink })
		if !ok {
			return nil, false
		}
		s = u.Unwrap()
	}
	return nil, false
}

// CapAnswer bounds an answer in place and returns it: every list longer than
// MaxAnswerItems keeps its first MaxAnswerItems elements and gains a sibling
// "<key>_count" with its full length, and every string longer than
// MaxAnswerText is cut, on a rune boundary, to fit. Nested maps are bounded
// the same way.
func CapAnswer(answer map[string]any) map[string]any {
	for k, v := range answer {
		switch x := v.(type) {
		case string:
			answer[k] = capText(x)
		case []any:
			if len(x) > MaxAnswerItems {
				answer[k+"_count"] = len(x)
				x = x[:MaxAnswerItems:MaxAnswerItems]
			}
			for i, e := range x {
				x[i] = capValue(e)
			}
			answer[k] = x
		case map[string]any:
			answer[k] = CapAnswer(x)
		}
	}
	return answer
}

func capValue(v any) any {
	switch x := v.(type) {
	case string:
		return capText(x)
	case map[string]any:
		return CapAnswer(x)
	}
	return v
}

func capText(s string) string {
	if len(s) <= MaxAnswerText {
		return s
	}
	cut := MaxAnswerText
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// PreviewingSink is an optional interface for a sink that can show the
// answer a write would give without keeping the write: it writes inside a
// transaction it then rolls back. The editor's preview uses it for a sink
// that continues after its write, so the steps after it see the real shape.
type PreviewingSink interface {
	Sink
	PreviewAnswer(ctx context.Context, msg Message) (map[string]any, error)
}
