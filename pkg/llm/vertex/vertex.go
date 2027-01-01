// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package vertex is the llm adapter for Google Cloud's Vertex AI: Claude,
// Gemini, and the open models it serves through its OpenAI-compatible API,
// all billed to and run in the customer's own Google Cloud project.
package vertex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/option"
	sdkvertex "github.com/anthropics/anthropic-sdk-go/vertex"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/gsoultan/hermod/pkg/llm"
	"github.com/gsoultan/hermod/pkg/llm/anthropic"
	"github.com/gsoultan/hermod/pkg/llm/gemini"
	"github.com/gsoultan/hermod/pkg/llm/openai"
)

const (
	name           = "vertex"
	scope          = "https://www.googleapis.com/auth/cloud-platform"
	googleTokenURL = google.JWTTokenURL
	tokenTimeout   = 30 * time.Second
	// maxPredictTexts is how many texts one :predict embedding call carries.
	maxPredictTexts = 100
)

// Config is one project and location of Vertex AI.
type Config struct {
	// Project is the Google Cloud project id. Empty means the service
	// account's own project.
	Project string
	// Location is a region (europe-west1), a multi-region (eu, us) or global.
	Location string
	// ServiceAccountKey is a service account's JSON key. The identity of the
	// machine Hermod runs on is never used: it belongs to no particular vhost.
	ServiceAccountKey string
	// BaseURL overrides the location's public endpoint (Private Service
	// Connect).
	BaseURL    string
	HTTPClient *http.Client

	tokenURL string // a test's token endpoint
}

// Provider is safe for concurrent use.
type Provider struct {
	root     string // .../v1/projects/P/locations/L
	tokenURL string
	tokens   oauth2.TokenSource
	client   *http.Client
	claude   *anthropic.Provider
	gemini   *gemini.Provider
	open     *openai.Provider
	schemas  llm.SchemaFallback
}

var (
	_ llm.Provider = (*Provider)(nil)
	_ llm.Embedder = (*Provider)(nil)

	locationPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	projectPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9.:-]*$`)
)

// New returns a Provider for cfg.
func New(cfg Config) (*Provider, error) {
	if !locationPattern.MatchString(cfg.Location) {
		return nil, fmt.Errorf("vertex: %q is not a location (use a region such as europe-west1, or eu, us or global)", cfg.Location)
	}
	if strings.TrimSpace(cfg.ServiceAccountKey) == "" {
		return nil, errors.New("vertex: a service account key is required")
	}
	// Only a service account's key is read. The other kinds of credential
	// file can name local files to read and commands to run.
	jwt, err := google.JWTConfigFromJSON([]byte(cfg.ServiceAccountKey), scope)
	if err != nil {
		return nil, errors.New("vertex: the key is not a service account's JSON key")
	}
	// Google's own address, whatever the key says.
	jwt.TokenURL = googleTokenURL
	if cfg.tokenURL != "" {
		jwt.TokenURL = cfg.tokenURL
	}
	project := cfg.Project
	if project == "" {
		project = projectOf(cfg.ServiceAccountKey)
	}
	if !projectPattern.MatchString(project) {
		return nil, fmt.Errorf("vertex: %q is not a Google Cloud project id", project)
	}

	base := cfg.HTTPClient
	if base == nil {
		base = llm.DefaultHTTPClient
	}
	tokens := jwt.TokenSource(context.WithValue(context.Background(), oauth2.HTTPClient,
		&http.Client{Transport: base.Transport, Timeout: tokenTimeout}))
	client := *base
	client.Transport = &oauth2.Transport{Source: tokens, Base: base.Transport}

	address := strings.TrimRight(cfg.BaseURL, "/")
	if address == "" {
		address = host(cfg.Location)
	}
	p := &Provider{
		root:   fmt.Sprintf("%s/v1/projects/%s/locations/%s", address, project, cfg.Location),
		tokens: tokens, tokenURL: jwt.TokenURL, client: &client,
	}
	p.claude = anthropic.New(anthropic.Config{Name: name, Options: []option.RequestOption{
		option.WithHTTPClient(base),
		sdkvertex.WithCredentials(context.Background(), cfg.Location, project, &google.Credentials{TokenSource: tokens}),
		option.WithBaseURL(address + "/"),
	}})
	p.gemini = gemini.New(gemini.Config{Name: name, HTTPClient: &client, Endpoint: p.googleModel})
	p.open = openai.New(openai.Config{
		Name: name, BaseURL: p.root + "/endpoints/openapi", HTTPClient: &client, LegacyMaxTokens: true,
	})
	return p, nil
}

// host is the public endpoint of a location.
func host(location string) string {
	switch location {
	case "global":
		return "https://aiplatform.googleapis.com"
	case "eu", "us":
		return "https://aiplatform." + location + ".rep.googleapis.com"
	}
	return "https://" + location + "-aiplatform.googleapis.com"
}

// Name implements llm.Provider.
func (p *Provider) Name() string { return name }

func (p *Provider) googleModel(model, method string) string {
	return p.root + "/publishers/google/models/" + url.PathEscape(model) + ":" + method
}

// authorize fetches the access token, which is cached until it expires, so
// that a refused key is reported as what it is rather than as a network
// failure worth retrying.
func (p *Provider) authorize(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := p.tokens.Token()
	if err == nil {
		return nil
	}
	out := &llm.APIError{Provider: name, Message: "Google did not accept the service account key: " + err.Error(), Retryable: true}
	var refused *oauth2.RetrieveError
	if errors.As(err, &refused) && refused.Response != nil {
		out.Status = refused.Response.StatusCode
		out.Retryable = llm.RetryableStatus(out.Status)
	}
	return out
}

// Chat implements llm.Provider. The model's name says which API serves it:
// claude-* is Anthropic's, publisher/model is an open model, and anything else
// is Google's.
func (p *Provider) Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	if req.Model == "" {
		return llm.ChatResponse{}, llm.ErrRequiresModel(name)
	}
	if err := p.authorize(ctx); err != nil {
		return llm.ChatResponse{}, err
	}
	switch {
	case strings.HasPrefix(req.Model, "claude"):
		return p.schemas.Chat(ctx, req, p.claude.Chat)
	case strings.Contains(req.Model, "/"):
		return p.schemas.Chat(ctx, req, p.open.Chat)
	}
	return p.gemini.Chat(ctx, req)
}

// Embed implements llm.Embedder. Gemini embedding models answer
// :embedContent, one text at a time; the others answer :predict.
func (p *Provider) Embed(ctx context.Context, req llm.EmbedRequest) (llm.EmbedResponse, error) {
	if req.Model == "" {
		return llm.EmbedResponse{}, llm.ErrRequiresModel(name)
	}
	if strings.HasPrefix(req.Model, "claude") {
		return llm.EmbedResponse{}, llm.ErrUnsupported
	}
	if err := p.authorize(ctx); err != nil {
		return llm.EmbedResponse{}, err
	}
	if strings.Contains(req.Model, "gemini") {
		return p.embedContent(ctx, req)
	}
	return p.predict(ctx, req)
}

func (p *Provider) embedContent(ctx context.Context, req llm.EmbedRequest) (llm.EmbedResponse, error) {
	out := llm.EmbedResponse{Model: req.Model, Vectors: make([][]float32, 0, len(req.Inputs))}
	for _, in := range req.Inputs {
		var reply struct {
			Embedding struct {
				Values []float32 `json:"values"`
			} `json:"embedding"`
			UsageMetadata struct {
				PromptTokenCount int64 `json:"promptTokenCount"`
			} `json:"usageMetadata"`
		}
		body := map[string]any{"content": map[string]any{"role": "user", "parts": []any{map[string]any{"text": in}}}}
		if _, err := llm.PostJSON(ctx, p.client, name, p.googleModel(req.Model, "embedContent"), nil, body, &reply); err != nil {
			return out, err
		}
		out.Vectors = append(out.Vectors, reply.Embedding.Values)
		out.Usage.InputTokens += reply.UsageMetadata.PromptTokenCount
	}
	return out, nil
}

func (p *Provider) predict(ctx context.Context, req llm.EmbedRequest) (llm.EmbedResponse, error) {
	out := llm.EmbedResponse{Model: req.Model, Vectors: make([][]float32, 0, len(req.Inputs))}
	task := "RETRIEVAL_DOCUMENT"
	if req.Query {
		task = "RETRIEVAL_QUERY"
	}
	for start := 0; start < len(req.Inputs); start += maxPredictTexts {
		texts := req.Inputs[start:min(start+maxPredictTexts, len(req.Inputs))]
		instances := make([]any, 0, len(texts))
		for _, in := range texts {
			instances = append(instances, map[string]any{"content": in, "task_type": task})
		}
		var reply struct {
			Predictions []struct {
				Embeddings struct {
					Values     []float32 `json:"values"`
					Statistics struct {
						TokenCount float64 `json:"token_count"`
					} `json:"statistics"`
				} `json:"embeddings"`
			} `json:"predictions"`
		}
		if _, err := llm.PostJSON(ctx, p.client, name, p.googleModel(req.Model, "predict"), nil, map[string]any{"instances": instances}, &reply); err != nil {
			return out, err
		}
		if len(reply.Predictions) != len(texts) {
			return out, fmt.Errorf("vertex: got %d embeddings for %d inputs", len(reply.Predictions), len(texts))
		}
		for _, pr := range reply.Predictions {
			out.Vectors = append(out.Vectors, pr.Embeddings.Values)
			out.Usage.InputTokens += int64(pr.Embeddings.Statistics.TokenCount)
		}
	}
	return out, nil
}

// projectOf is the project a service account's key belongs to.
func projectOf(key string) string {
	var f struct {
		ProjectID string `json:"project_id"`
	}
	_ = json.Unmarshal([]byte(key), &f)
	return f.ProjectID
}
