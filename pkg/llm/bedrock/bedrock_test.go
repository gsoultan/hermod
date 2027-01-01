// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package bedrock

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gsoultan/hermod/pkg/llm"
)

type captured struct {
	path, auth, date, rawPath string
	body                      map[string]any
}

// fakeBedrock answers every request with reply and remembers what it was sent.
func fakeBedrock(t *testing.T, reply func(n int, c captured) (int, string)) (*httptest.Server, *[]captured) {
	t.Helper()
	var got []captured
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := captured{path: r.URL.Path, rawPath: r.URL.EscapedPath(), auth: r.Header.Get("Authorization"), date: r.Header.Get("X-Amz-Date")}
		if err := json.NewDecoder(r.Body).Decode(&c.body); err != nil {
			t.Errorf("request body: %v", err)
		}
		got = append(got, c)
		status, body := reply(len(got), c)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

func newProvider(t *testing.T, cfg Config) *Provider {
	t.Helper()
	if cfg.Region == "" {
		cfg.Region = "eu-west-1"
	}
	p, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return p
}

const textReply = `{"output":{"message":{"role":"assistant","content":[{"reasoningContent":{}},{"text":"hello"}]}},
	"stopReason":"end_turn","usage":{"inputTokens":7,"outputTokens":3,"totalTokens":10},"metrics":{"latencyMs":5}}`

func TestChatSpeaksConverseWithABearerKey(t *testing.T) {
	srv, got := fakeBedrock(t, func(int, captured) (int, string) { return 200, textReply })
	p := newProvider(t, Config{BaseURL: srv.URL, APIKey: "abc"})
	temp := 0.5
	resp, err := p.Chat(t.Context(), llm.ChatRequest{
		Model: "amazon.nova-pro-v1:0", System: "be brief", MaxTokens: 50, Temperature: &temp,
		Messages: []llm.Message{{Role: llm.RoleUser, Text: "hi"}},
	})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if resp.Text != "hello" || resp.StopReason != llm.StopEnd || resp.Usage != (llm.Usage{InputTokens: 7, OutputTokens: 3}) ||
		resp.Provider != "bedrock" || resp.Model != "amazon.nova-pro-v1:0" {
		t.Errorf("resp = %+v", resp)
	}
	c := (*got)[0]
	if c.rawPath != "/model/amazon.nova-pro-v1%3A0/converse" {
		t.Errorf("path = %s", c.rawPath)
	}
	if c.auth != "Bearer abc" {
		t.Errorf("Authorization = %q", c.auth)
	}
	inf, _ := c.body["inferenceConfig"].(map[string]any)
	if inf["maxTokens"] != float64(50) || inf["temperature"] != 0.5 {
		t.Errorf("inferenceConfig = %v", inf)
	}
}

func TestChatOmitsTemperatureForClaude(t *testing.T) {
	srv, got := fakeBedrock(t, func(int, captured) (int, string) { return 200, textReply })
	p := newProvider(t, Config{BaseURL: srv.URL, APIKey: "abc"})
	temp := 0.5
	if _, err := p.Chat(t.Context(), llm.ChatRequest{
		Model: "eu.anthropic.claude-x", Temperature: &temp, Messages: []llm.Message{{Role: llm.RoleUser, Text: "hi"}},
	}); err != nil {
		t.Fatal(err)
	}
	inf, _ := (*got)[0].body["inferenceConfig"].(map[string]any)
	if _, sent := inf["temperature"]; sent {
		t.Error("current Claude models refuse a temperature, and one was sent")
	}
}

func TestChatCarriesToolCallsBothWays(t *testing.T) {
	srv, got := fakeBedrock(t, func(int, captured) (int, string) {
		return 200, `{"output":{"message":{"role":"assistant","content":[{"toolUse":{"toolUseId":"t2","name":"find","input":{"q":1}}}]}},"stopReason":"tool_use","usage":{}}`
	})
	p := newProvider(t, Config{BaseURL: srv.URL, APIKey: "abc"})
	resp, err := p.Chat(t.Context(), llm.ChatRequest{
		Model: "m",
		Messages: []llm.Message{
			{Role: llm.RoleUser, Text: "go"},
			{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "t1", Name: "find"}}},
			{Role: llm.RoleUser, ToolResults: []llm.ToolResult{{CallID: "t1", Name: "find", IsError: true}}},
		},
		Tools: []llm.ToolSpec{{Name: "find", Description: "d", Schema: map[string]any{"type": "object"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.StopReason != llm.StopToolUse || len(resp.ToolCalls) != 1 || resp.ToolCalls[0].ID != "t2" || string(resp.ToolCalls[0].Input) != `{"q":1}` {
		t.Errorf("resp = %+v", resp)
	}
	raw, _ := json.Marshal((*got)[0].body)
	for _, want := range []string{
		`"toolUse":{"input":{},"name":"find","toolUseId":"t1"}`,
		`"status":"error"`,
		`"toolUseId":"t1"`,
		`"inputSchema":{"json":{"type":"object"}}`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("request lacks %s: %s", want, raw)
		}
	}
	if strings.Contains(string(raw), `"text":""`) {
		t.Error("Bedrock refuses a blank text block, and one was sent for the empty tool result")
	}
}

func TestChatAsksForStructuredOutputWithTheSchemaAsText(t *testing.T) {
	srv, got := fakeBedrock(t, func(int, captured) (int, string) { return 200, textReply })
	p := newProvider(t, Config{BaseURL: srv.URL, APIKey: "abc"})
	schema := map[string]any{"type": "object", "properties": map[string]any{
		"who": map[string]any{"type": "object", "properties": map[string]any{}},
	}}
	if _, err := p.Chat(t.Context(), llm.ChatRequest{Model: "m", ResponseSchema: schema, Messages: []llm.Message{{Role: llm.RoleUser, Text: "x"}}}); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal((*got)[0].body["outputConfig"])
	// Bedrock takes the schema as a JSON string and refuses an object that
	// does not set additionalProperties to false.
	if !strings.Contains(string(out), `"schema":"{`) || strings.Count(string(out), `additionalProperties\":false`) != 2 {
		t.Errorf("outputConfig = %s", out)
	}
	if _, touched := schema["additionalProperties"]; touched {
		t.Error("the caller's schema was modified")
	}
}

func TestChatFallsBackToAPromptedSchemaForAModelWithoutStructuredOutput(t *testing.T) {
	srv, got := fakeBedrock(t, func(_ int, c captured) (int, string) {
		if c.body["outputConfig"] != nil {
			return 400, `{"message":"This model doesn't support the outputConfig field"}`
		}
		return 200, textReply
	})
	p := newProvider(t, Config{BaseURL: srv.URL, APIKey: "abc"})
	req := llm.ChatRequest{Model: "m", ResponseSchema: map[string]any{"type": "object"}, Messages: []llm.Message{{Role: llm.RoleUser, Text: "x"}}}
	for range 2 {
		if _, err := p.Chat(t.Context(), req); err != nil {
			t.Fatal(err)
		}
	}
	if len(*got) != 3 {
		t.Fatalf("%d requests, want 3: the refusal should be remembered", len(*got))
	}
	sys, _ := json.Marshal((*got)[1].body["system"])
	if !strings.Contains(string(sys), "JSON Schema") {
		t.Errorf("the schema was not put in the prompt: %s", sys)
	}
}

func TestAccessKeysSignTheRequest(t *testing.T) {
	srv, got := fakeBedrock(t, func(int, captured) (int, string) { return 200, textReply })
	p := newProvider(t, Config{BaseURL: srv.URL, AccessKeyID: "AKIDEXAMPLE", APIKey: "secret"})
	if _, err := p.Chat(t.Context(), llm.ChatRequest{Model: "m:0", Messages: []llm.Message{{Role: llm.RoleUser, Text: "x"}}}); err != nil {
		t.Fatal(err)
	}
	c := (*got)[0]
	if !strings.HasPrefix(c.auth, "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/") || !strings.Contains(c.auth, "/eu-west-1/bedrock/aws4_request") || c.date == "" {
		t.Errorf("Authorization = %q, date = %q", c.auth, c.date)
	}
	if strings.Contains(c.auth, "secret") {
		t.Error("the secret key was sent")
	}
}

func TestErrorsSayWhetherToRetry(t *testing.T) {
	for status, retry := range map[int]bool{429: true, 503: true, 403: false, 400: false} {
		srv, _ := fakeBedrock(t, func(int, captured) (int, string) { return status, `{"message":"no"}` })
		p := newProvider(t, Config{BaseURL: srv.URL, APIKey: "abc"})
		_, err := p.Chat(t.Context(), llm.ChatRequest{Model: "m", Messages: []llm.Message{{Role: llm.RoleUser, Text: "x"}}})
		var apiErr *llm.APIError
		if !errors.As(err, &apiErr) || apiErr.Status != status || apiErr.Message != "no" || apiErr.Retryable != retry {
			t.Errorf("status %d: err = %#v", status, err)
		}
	}
}

func TestEmbedTitanOneCallPerText(t *testing.T) {
	srv, got := fakeBedrock(t, func(n int, _ captured) (int, string) {
		return 200, `{"embedding":[` + []string{"1", "2"}[n-1] + `],"inputTextTokenCount":4}`
	})
	p := newProvider(t, Config{BaseURL: srv.URL, APIKey: "abc"})
	resp, err := p.Embed(t.Context(), llm.EmbedRequest{Model: "amazon.titan-embed-text-v2:0", Inputs: []string{"a", "b"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Vectors) != 2 || resp.Vectors[1][0] != 2 || resp.Usage.InputTokens != 8 {
		t.Errorf("resp = %+v", resp)
	}
	if (*got)[0].body["inputText"] != "a" {
		t.Errorf("body = %v", (*got)[0].body)
	}
}

func TestEmbedCohereReadsBothAnswerShapesAndSaysWhatTheTextIsFor(t *testing.T) {
	for _, reply := range []string{`{"embeddings":[[1],[2]]}`, `{"embeddings":{"float":[[1],[2]]}}`} {
		srv, got := fakeBedrock(t, func(int, captured) (int, string) { return 200, reply })
		p := newProvider(t, Config{BaseURL: srv.URL, APIKey: "abc"})
		resp, err := p.Embed(t.Context(), llm.EmbedRequest{Model: "eu.cohere.embed-v4:0", Inputs: []string{"a", "b"}, Query: true})
		if err != nil {
			t.Fatal(err)
		}
		if len(resp.Vectors) != 2 || resp.Vectors[1][0] != 2 {
			t.Errorf("resp = %+v", resp)
		}
		if (*got)[0].body["input_type"] != "search_query" {
			t.Errorf("input_type = %v", (*got)[0].body["input_type"])
		}
	}
}

func TestEmbedRefusesAModelItCannotSpeakTo(t *testing.T) {
	p := newProvider(t, Config{APIKey: "abc"})
	if _, err := p.Embed(t.Context(), llm.EmbedRequest{Model: "anthropic.claude-x", Inputs: []string{"a"}}); !errors.Is(err, llm.ErrUnsupported) {
		t.Errorf("err = %v", err)
	}
}

// The region is part of the host name, so text that is not a region could
// send the request, key included, to another server.
func TestNewRefusesABadRegionAndAMissingKey(t *testing.T) {
	for _, region := range []string{"", "evil.example/#", "eu-west-1.evil.example", "EU WEST"} {
		if _, err := New(Config{Region: region, APIKey: "k"}); err == nil {
			t.Errorf("region %q was accepted", region)
		}
	}
	if _, err := New(Config{Region: "eu-west-1"}); err == nil {
		t.Error("a connection with no key was accepted; the server's own AWS identity must not be borrowed")
	}
}
