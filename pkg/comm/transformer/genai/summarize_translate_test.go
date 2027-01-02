// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package genai

import (
	"strings"
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/llm"
)

// systemText is the system prompt of the last call.
func (f *fakeLLM) systemText() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	first := f.bodies[len(f.bodies)-1]["messages"].([]any)[0].(map[string]any)
	s, _ := first["content"].(string)
	return s
}

func TestSummarize_OneFieldIsSentAsTextAndTheSummaryKept(t *testing.T) {
	f := newFakeLLM(t, "  The parcel broke.  ")
	data, err := run(t, "ai_summarize", f.config(map[string]any{
		"inputFields": "body", "focus": "what went wrong", "language": "French",
	}), map[string]any{"body": "Long story about a parcel.", "card": "4111111111111111"})
	if err != nil {
		t.Fatal(err)
	}
	if data["summary"] != "The parcel broke." || data["body"] != "Long story about a parcel." {
		t.Fatalf("data = %v", data)
	}
	if got := f.lastUserText(); !strings.Contains(got, "Long story about a parcel.") || strings.Contains(got, "4111") || strings.Contains(got, `{"body"`) {
		t.Errorf("sent %q, want the one field as plain text", got)
	}
	for _, want := range []string{"3 sentences", "what went wrong", "French"} {
		if !strings.Contains(f.systemText(), want) {
			t.Errorf("system prompt lacks %q: %q", want, f.systemText())
		}
	}
}

func TestSummarize_WholeRecordHonoursMasking(t *testing.T) {
	f := newFakeLLM(t, "ok")
	if _, err := run(t, "ai_summarize", f.config(map[string]any{"maskFields": "email", "targetField": "brief"}),
		map[string]any{"name": "Ada", "email": "ada@example.com"}); err != nil {
		t.Fatal(err)
	}
	if got := f.lastUserText(); !strings.Contains(got, `"name":"Ada"`) || strings.Contains(got, "ada@example.com") {
		t.Fatalf("sent %q", got)
	}
}

func TestSummarize_Styles(t *testing.T) {
	cases := map[string]struct {
		cfg  map[string]any
		want string
	}{
		"bullets":       {map[string]any{"style": "bullets", "length": "5"}, "5 bullet points"},
		"headline":      {map[string]any{"style": "headline"}, "one headline"},
		"one sentence":  {map[string]any{"length": float64(1)}, "1 sentence,"},
		"capped length": {map[string]any{"length": "900"}, "20 sentences"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFakeLLM(t, "ok")
			if _, err := run(t, "ai_summarize", f.config(c.cfg), map[string]any{"a": "b"}); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(f.systemText(), c.want) {
				t.Errorf("system = %q, want %q", f.systemText(), c.want)
			}
		})
	}
	f := newFakeLLM(t, "ok")
	if _, err := run(t, "ai_summarize", f.config(map[string]any{"style": "haiku"}), map[string]any{"a": "b"}); err == nil {
		t.Error("an unknown style must fail rather than be ignored")
	}
}

// A blank text has an empty summary and costs no call; a field the record does
// not have is a mistake in the step and must not pass for a blank one.
func TestSummarize_BlankTextMakesNoCallAndAMissingFieldFails(t *testing.T) {
	f := newFakeLLM(t, "invented")
	data, err := run(t, "ai_summarize", f.config(map[string]any{"inputFields": "body"}), map[string]any{"body": "  "})
	if err != nil || data["summary"] != "" || f.calls() != 0 {
		t.Fatalf("summary = %v, calls = %d, err = %v", data["summary"], f.calls(), err)
	}
	data, err = run(t, "ai_summarize", f.config(map[string]any{"inputFields": "body"}), map[string]any{"body": nil})
	if err != nil || data["summary"] != "" || f.calls() != 0 {
		t.Fatalf("null: summary = %v, calls = %d, err = %v", data["summary"], f.calls(), err)
	}
	if _, err = run(t, "ai_summarize", f.config(map[string]any{"inputFields": "bodi"}), map[string]any{"body": "x"}); err == nil || !strings.Contains(err.Error(), "bodi") {
		t.Fatalf("err = %v, want one naming the missing field", err)
	}
}

func TestTranslate_TranslatesEachFieldInOneCall(t *testing.T) {
	f := newFakeLLM(t, `{"t1":"Hello","t2":"World"}`)
	data, err := run(t, "ai_translate", f.config(map[string]any{
		"fields": "title, after.body, count, note", "targetLanguage": "English", "sourceLanguage": "Indonesian",
		"instructions": "Keep SKU codes.",
	}), map[string]any{"title": "Halo", "body": "Dunia", "count": 3, "note": nil, "secret": "s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	if data["title_translated"] != "Hello" || data["body_translated"] != "World" || data["title"] != "Halo" {
		t.Fatalf("data = %v", data)
	}
	if data["count_translated"] != 3 {
		t.Errorf("a number has nothing to translate and is copied as it is: %v", data["count_translated"])
	}
	if v, ok := data["note_translated"]; !ok || v != nil {
		t.Errorf("an empty field keeps its value: %v %v", v, ok)
	}
	if f.calls() != 1 || strings.Contains(f.lastUserText(), "s3cret") {
		t.Errorf("calls = %d, sent %q", f.calls(), f.lastUserText())
	}
	for _, want := range []string{"from Indonesian", "into English", "Keep SKU codes."} {
		if !strings.Contains(f.systemText(), want) {
			t.Errorf("system prompt lacks %q: %q", want, f.systemText())
		}
	}
}

func TestTranslate_ReplaceAndSuffix(t *testing.T) {
	f := newFakeLLM(t, `{"t1":"Hello"}`)
	data, err := run(t, "ai_translate", f.config(map[string]any{"fields": "title", "targetLanguage": "English", "replace": true}), map[string]any{"title": "Halo"})
	if err != nil || data["title"] != "Hello" || len(data) != 1 {
		t.Fatalf("data = %v, err = %v", data, err)
	}
	data, err = run(t, "ai_translate", f.config(map[string]any{"fields": []any{"title"}, "targetLanguage": "English", "suffix": "_en"}), map[string]any{"title": "Halo"})
	if err != nil || data["title_en"] != "Hello" {
		t.Fatalf("data = %v, err = %v", data, err)
	}
}

// An answer that leaves a field out is asked for again, and never written as
// half a translation.
func TestTranslate_IncompleteAnswerIsRetriedThenFails(t *testing.T) {
	f := newFakeLLM(t, `{"t1":"Hello"}`, `{"t1":"Hello","t2":"World"}`)
	cfg := map[string]any{"fields": "a,b", "targetLanguage": "English", "usageField": "u"}
	data, err := run(t, "ai_translate", f.config(cfg), map[string]any{"a": "Halo", "b": "Dunia"})
	if err != nil || data["b_translated"] != "World" || f.calls() != 2 {
		t.Fatalf("data = %v, calls = %d, err = %v", data, f.calls(), err)
	}
	if u, _ := data["u"].(map[string]any); u["input_tokens"] != int64(20) {
		t.Errorf("usage counts both calls: %v", data["u"])
	}
	g := newFakeLLM(t, `{"t1":"Hello"}`)
	if _, err := run(t, "ai_translate", g.config(cfg), map[string]any{"a": "Halo", "b": "Dunia"}); err == nil || g.calls() != 2 {
		t.Fatalf("calls = %d, err = %v", g.calls(), err)
	}
}

func TestTranslate_Settings(t *testing.T) {
	f := newFakeLLM(t, `{"t1":"x"}`)
	for name, cfg := range map[string]map[string]any{
		"no fields":     {"targetLanguage": "English"},
		"no language":   {"fields": "a"},
		"missing field": {"fields": "nope", "targetLanguage": "English"},
	} {
		if _, err := run(t, "ai_translate", f.config(cfg), map[string]any{"a": "Halo"}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// Nothing to translate costs no call.
	data, err := run(t, "ai_translate", f.config(map[string]any{"fields": "a", "targetLanguage": "English"}), map[string]any{"a": " "})
	if err != nil || data["a_translated"] != " " || f.calls() != 0 {
		t.Fatalf("data = %v, calls = %d, err = %v", data, f.calls(), err)
	}
}

func TestTranslate_MasksPersonalDataBeforeSending(t *testing.T) {
	f := newFakeLLM(t, `{"t1":"Write to me"}`)
	if _, err := run(t, "ai_translate", f.config(map[string]any{"fields": "a", "targetLanguage": "English", "maskPII": true}),
		map[string]any{"a": "Tulis ke ada@example.com"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(f.lastUserText(), "ada@example.com") {
		t.Fatalf("sent %q", f.lastUserText())
	}
}

// A summary cut off by the token limit reads like a whole one.
func TestSummarize_CutOffAnswerFails(t *testing.T) {
	if err := cutOff(llm.ChatResponse{StopReason: llm.StopMaxTokens}); err == nil {
		t.Fatal("no error for an answer that hit maxTokens")
	}
	if err := cutOff(llm.ChatResponse{StopReason: llm.StopEnd}); err != nil {
		t.Fatal(err)
	}
}

// The form offers the answer cache and the estimate to every AI step, so both
// have to work here.
func TestSummarizeAndTranslate_AreSizedAndKept(t *testing.T) {
	cases := map[string]struct {
		answer, field string
		cfg           map[string]any
	}{
		"ai_summarize": {"Short.", "summary", map[string]any{"inputFields": "body"}},
		"ai_translate": {`{"t1":"Bonjour"}`, "body_translated", map[string]any{"fields": "body", "targetLanguage": "French"}},
	}
	for node, c := range cases {
		t.Run(node, func(t *testing.T) {
			f := newFakeLLM(t, c.answer)
			c.cfg["cacheAnswers"] = true
			cfg, data := f.config(c.cfg), map[string]any{"body": "Hello, this is kept"}

			msg := message.AcquireMessage()
			msg.SetData("body", data["body"])
			size, err := Size(t.Context(), node, cfg, msg)
			if err != nil || size.InputTokens == 0 || size.MaxOutputTokens == 0 || size.Cached || f.calls() != 0 {
				t.Fatalf("Size = %+v, %v after %d calls", size, err, f.calls())
			}
			first, err := run(t, node, cfg, data)
			if err != nil {
				t.Fatal(err)
			}
			second, err := run(t, node, cfg, data)
			if err != nil {
				t.Fatal(err)
			}
			if f.calls() != 1 || first[c.field] == nil || first[c.field] != second[c.field] {
				t.Fatalf("%d calls, answers %v and %v", f.calls(), first[c.field], second[c.field])
			}
			if size, err := Size(t.Context(), node, cfg, msg); err != nil || !size.Cached {
				t.Fatalf("Size = %+v, %v; want cached", size, err)
			}
		})
	}
}
