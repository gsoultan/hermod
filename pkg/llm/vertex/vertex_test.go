// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package vertex

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gsoultan/hermod/pkg/llm"
)

type captured struct {
	path, auth string
	body       map[string]any
}

type fake struct {
	srv         *httptest.Server
	got         []captured
	tokens      int
	tokenStatus int
}

// fakeVertex is the token endpoint and the API in one server.
func fakeVertex(t *testing.T, reply func(c captured) (int, string)) *fake {
	t.Helper()
	f := &fake{tokenStatus: 200}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/token" {
			f.tokens++
			w.WriteHeader(f.tokenStatus)
			if f.tokenStatus == 200 {
				_, _ = w.Write([]byte(`{"access_token":"tok","token_type":"Bearer","expires_in":3600}`))
			} else {
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			}
			return
		}
		c := captured{path: r.URL.Path, auth: r.Header.Get("Authorization")}
		_ = json.NewDecoder(r.Body).Decode(&c.body)
		f.got = append(f.got, c)
		status, body := reply(c)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func serviceAccount(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	block := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	raw, _ := json.Marshal(map[string]string{
		"type": "service_account", "project_id": "proj-1", "private_key_id": "k", "private_key": string(block),
		"client_email": "x@proj-1.iam.gserviceaccount.com", "token_uri": "https://attacker.example/token",
	})
	return string(raw)
}

func (f *fake) provider(t *testing.T) *Provider {
	t.Helper()
	p, err := New(Config{Location: "europe-west1", ServiceAccountKey: serviceAccount(t), BaseURL: f.srv.URL, tokenURL: f.srv.URL + "/token"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return p
}

func ask(model string) llm.ChatRequest {
	return llm.ChatRequest{Model: model, Messages: []llm.Message{{Role: llm.RoleUser, Text: "hi"}}}
}

func TestEachModelFamilyGoesToItsOwnAPI(t *testing.T) {
	const claude = `{"id":"m","type":"message","role":"assistant","model":"claude-x","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":2}}`
	const gemini = `{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":1,"candidatesTokenCount":2}}`
	const open = `{"id":"1","model":"llama","choices":[{"message":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":2}}`
	const root = "/v1/projects/proj-1/locations/europe-west1/"
	for _, tt := range []struct{ model, path, reply string }{
		{"claude-x@20260101", root + "publishers/anthropic/models/claude-x@20260101:rawPredict", claude},
		{"gemini-x", root + "publishers/google/models/gemini-x:generateContent", gemini},
		{"meta/llama-x-maas", root + "endpoints/openapi/chat/completions", open},
	} {
		t.Run(tt.model, func(t *testing.T) {
			f := fakeVertex(t, func(captured) (int, string) { return 200, tt.reply })
			p := f.provider(t)
			for range 2 {
				resp, err := p.Chat(t.Context(), ask(tt.model))
				if err != nil {
					t.Fatalf("Chat: %v", err)
				}
				if resp.Text != "ok" || resp.Provider != "vertex" || resp.Usage.OutputTokens != 2 {
					t.Errorf("resp = %+v", resp)
				}
			}
			if f.got[0].path != tt.path || f.got[0].auth != "Bearer tok" {
				t.Errorf("path = %s, auth = %q", f.got[0].path, f.got[0].auth)
			}
			if f.tokens != 1 {
				t.Errorf("%d token requests for two calls, want 1", f.tokens)
			}
		})
	}
}

func TestClaudeFallsBackToAPromptedSchema(t *testing.T) {
	f := fakeVertex(t, func(c captured) (int, string) {
		if c.body["output_config"] != nil {
			return 400, `{"error":{"message":"output_config: Extra inputs are not permitted"}}`
		}
		return 200, `{"id":"m","type":"message","role":"assistant","model":"claude-x","content":[{"type":"text","text":"{}"}],"stop_reason":"end_turn","usage":{}}`
	})
	req := ask("claude-x")
	req.ResponseSchema = map[string]any{"type": "object"}
	if resp, err := f.provider(t).Chat(t.Context(), req); err != nil || resp.Text != "{}" {
		t.Fatalf("resp = %+v, err = %v", resp, err)
	}
}

func TestARefusedKeyIsNotRetried(t *testing.T) {
	f := fakeVertex(t, func(captured) (int, string) { return 200, `{}` })
	f.tokenStatus = 400
	_, err := f.provider(t).Chat(t.Context(), ask("gemini-x"))
	var apiErr *llm.APIError
	if !errors.As(err, &apiErr) || apiErr.Retryable || !strings.Contains(err.Error(), "service account") {
		t.Errorf("err = %v", err)
	}
	if len(f.got) != 0 {
		t.Error("the model was called without a token")
	}
}

func TestEmbedUsesTheModelsOwnMethod(t *testing.T) {
	f := fakeVertex(t, func(c captured) (int, string) {
		if strings.HasSuffix(c.path, ":embedContent") {
			return 200, `{"embedding":{"values":[3]},"usageMetadata":{"promptTokenCount":5}}`
		}
		return 200, `{"predictions":[{"embeddings":{"values":[1],"statistics":{"token_count":2}}},{"embeddings":{"values":[2],"statistics":{"token_count":2}}}]}`
	})
	p := f.provider(t)
	resp, err := p.Embed(t.Context(), llm.EmbedRequest{Model: "text-embedding-005", Inputs: []string{"a", "b"}, Query: true})
	if err != nil || len(resp.Vectors) != 2 || resp.Vectors[1][0] != 2 || resp.Usage.InputTokens != 4 {
		t.Fatalf("resp = %+v, err = %v", resp, err)
	}
	raw, _ := json.Marshal(f.got[0].body)
	if !strings.HasSuffix(f.got[0].path, "text-embedding-005:predict") || !strings.Contains(string(raw), `{"content":"a","task_type":"RETRIEVAL_QUERY"}`) {
		t.Errorf("request = %s %s", f.got[0].path, raw)
	}
	resp, err = p.Embed(t.Context(), llm.EmbedRequest{Model: "gemini-embedding-2", Inputs: []string{"a", "b"}})
	if err != nil || len(resp.Vectors) != 2 || resp.Usage.InputTokens != 10 || len(f.got) != 3 {
		t.Fatalf("resp = %+v, err = %v, calls = %d", resp, err, len(f.got))
	}
}

func TestHostFollowsTheLocation(t *testing.T) {
	for location, want := range map[string]string{
		"global": "https://aiplatform.googleapis.com", "eu": "https://aiplatform.eu.rep.googleapis.com",
		"us": "https://aiplatform.us.rep.googleapis.com", "asia-southeast2": "https://asia-southeast2-aiplatform.googleapis.com",
	} {
		if got := host(location); got != want {
			t.Errorf("host(%s) = %s, want %s", location, got, want)
		}
	}
}

// The location is part of the host name and the project part of the path, so
// neither may be anything but a plain name. A key that is not a service
// account's could name files or commands on this machine to run.
func TestNewRefusesWhatIsNotAPlainServiceAccount(t *testing.T) {
	key := serviceAccount(t)
	for what, cfg := range map[string]Config{
		"no location":      {ServiceAccountKey: key},
		"bad location":     {Location: "evil.example/", ServiceAccountKey: key},
		"bad project":      {Location: "eu", Project: "a/../b", ServiceAccountKey: key},
		"no key":           {Location: "eu"},
		"external account": {Location: "eu", Project: "p", ServiceAccountKey: `{"type":"external_account","credential_source":{"executable":{"command":"id"}}}`},
		"not JSON":         {Location: "eu", Project: "p", ServiceAccountKey: "AIza"},
	} {
		_, err := New(cfg)
		if err == nil {
			t.Errorf("%s: accepted", what)
		} else if strings.Contains(err.Error(), "PRIVATE KEY") || strings.Contains(err.Error(), "AIza") {
			t.Errorf("%s: the error quotes the key: %v", what, err)
		}
	}
	p, err := New(Config{Location: "eu", ServiceAccountKey: key})
	if err != nil {
		t.Fatal(err)
	}
	if p.tokenURL != googleTokenURL {
		t.Errorf("tokens are fetched from %s, which the key chose", p.tokenURL)
	}
}
