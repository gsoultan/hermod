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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/xeipuuv/gojsonschema"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/transformer"
	"github.com/gsoultan/hermod/pkg/comm/transformer/core"
	"github.com/gsoultan/hermod/pkg/llm"
)

func init() {
	transformer.Register("ai_extract", &ExtractTransformer{})
}

// ExtractTransformer pulls structured fields out of a message: the model is
// asked for a JSON object matching a JSON Schema, the answer is validated,
// and one retry is made with the validation errors before the node fails.
//
// Config: schema (required, JSON Schema as text or object), instructions,
// inputFields, maskFields, maskPII, targetField ("" merges the fields into the
// message), usageField, and the connection keys read by ProviderFor.
type ExtractTransformer struct{}

const extractSystem = "You extract structured data. Use only information present in the input. " +
	"Use null for anything the input does not state. Answer with a single JSON object that matches the schema."

// Transform implements transformer.Transformer.
func (t *ExtractTransformer) Transform(ctx context.Context, msg hermod.Message, config map[string]any) (hermod.Message, error) {
	if msg == nil {
		return nil, nil
	}
	schema, validator, err := loadSchema(config["schema"])
	if err != nil {
		return nil, fmt.Errorf("ai_extract: %w", err)
	}
	user := "Input:\n" + inputJSON(msg, config)
	if instr := strings.TrimSpace(core.GetConfigString(config, "instructions")); instr != "" {
		user = instr + "\n\n" + user
	}
	req := llm.ChatRequest{
		System:         extractSystem,
		Messages:       []llm.Message{{Role: llm.RoleUser, Text: user}},
		ResponseSchema: schema,
	}

	obj, resp, err := askForObject(ctx, msg, config, req, validator)
	if err != nil {
		return nil, fmt.Errorf("ai_extract: %w", err)
	}
	writeObject(msg, core.GetConfigString(config, "targetField"), obj)
	writeUsage(msg, config, resp)
	return msg, nil
}

// askForObject returns a JSON object that satisfies validator, from the answer
// cache or from the model, with the response that held it.
func askForObject(ctx context.Context, msg hermod.Message, config map[string]any, req llm.ChatRequest, validator *gojsonschema.Schema) (map[string]any, llm.ChatResponse, error) {
	resp, err := ask(ctx, config, msg, req, func(ctx context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
		return extract(ctx, config, msg, req, validator)
	})
	if err != nil {
		return nil, resp, err
	}
	obj, problems := validate(validator, resp.Text)
	if problems != "" {
		return nil, resp, fmt.Errorf("the answer did not match the schema: %s", problems)
	}
	return obj, resp, nil
}

// extract asks for an object matching the schema, and once more, with what was
// wrong, when the first answer does not. The response is the last answer, with
// the usage and the cost of both.
func extract(ctx context.Context, config map[string]any, msg hermod.Message, req llm.ChatRequest, validator *gojsonschema.Schema) (llm.ChatResponse, error) {
	first, err := chat(ctx, config, msg, req)
	if err != nil {
		return first, err
	}
	_, problems := validate(validator, first.Text)
	if problems == "" {
		return first, nil
	}
	req.Messages = append(req.Messages,
		llm.Message{Role: llm.RoleAssistant, Text: first.Text},
		llm.Message{Role: llm.RoleUser, Text: "That answer does not match the schema: " + problems + "\nAnswer again with only the corrected JSON object."},
	)
	second, err := chat(ctx, config, msg, req)
	second.Usage = first.Usage.Add(second.Usage)
	second.Cost = first.Cost.Add(second.Cost)
	second.Fallback = first.Fallback || second.Fallback
	if err != nil {
		return second, err
	}
	if _, problems = validate(validator, second.Text); problems != "" {
		return second, fmt.Errorf("the answer did not match the schema: %s", problems)
	}
	return second, nil
}

// loadSchema accepts the schema as JSON text or as an already-decoded object.
func loadSchema(raw any) (map[string]any, *gojsonschema.Schema, error) {
	var schema map[string]any
	switch v := raw.(type) {
	case map[string]any:
		schema = v
	case string:
		if strings.TrimSpace(v) == "" {
			return nil, nil, errors.New("a JSON Schema is required")
		}
		if err := json.Unmarshal([]byte(v), &schema); err != nil {
			return nil, nil, fmt.Errorf("the schema is not valid JSON: %w", err)
		}
	default:
		return nil, nil, errors.New("a JSON Schema is required")
	}
	compiled, err := gojsonschema.NewSchema(gojsonschema.NewGoLoader(schema))
	if err != nil {
		return nil, nil, fmt.Errorf("the schema is not a valid JSON Schema: %w", err)
	}
	return schema, compiled, nil
}

// validate parses text as a JSON object and checks it; problems is "" when
// the object is valid.
func validate(s *gojsonschema.Schema, text string) (map[string]any, string) {
	obj, err := parseJSONObject(text)
	if err != nil {
		return nil, err.Error()
	}
	res, err := s.Validate(gojsonschema.NewGoLoader(obj))
	if err != nil {
		return nil, err.Error()
	}
	if res.Valid() {
		return obj, ""
	}
	msgs := make([]string, 0, len(res.Errors()))
	for _, e := range res.Errors() {
		msgs = append(msgs, e.String())
	}
	return nil, strings.Join(msgs, "; ")
}
