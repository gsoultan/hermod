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

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/transformer"
	"github.com/gsoultan/hermod/pkg/comm/transformer/core"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai/memory"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
	"github.com/gsoultan/hermod/pkg/llm"
)

func init() {
	transformer.Register("ai_prompt", &PromptTransformer{})
}

// DefaultPromptField is where ai_prompt writes a text answer by default.
const DefaultPromptField = "ai_output"

// PromptTransformer sends a templated prompt to a model and writes the answer
// into the message.
//
// Config: prompt (required; {{.field}} tokens read the message), system (read
// the same way), includeData (append the selected input as JSON), inputFields, maskFields,
// maskPII, outputMode ("text" or "json"), targetField, usageField, memory
// (see package memory: earlier exchanges of the message's conversation are
// sent ahead of it, and the new exchange is remembered), and the connection
// keys read by ProviderFor.
type PromptTransformer struct{}

// Transform implements transformer.Transformer.
func (t *PromptTransformer) Transform(ctx context.Context, msg hermod.Message, config map[string]any) (hermod.Message, error) {
	if msg == nil {
		return nil, nil
	}
	tmpl := core.GetConfigString(config, "prompt")
	if strings.TrimSpace(tmpl) == "" {
		return nil, errors.New("ai_prompt: a prompt is required")
	}
	user := evaluator.ResolveTemplateMsg(tmpl, msg)
	if include, _ := config["includeData"].(bool); include {
		user += "\n\nInput:\n" + inputJSON(msg, config)
	}
	jsonOut := core.GetConfigString(config, "outputMode") == "json"
	// Read like the prompt, so the editor's fields, secrets and functions mean
	// the same thing in both boxes.
	system := evaluator.ResolveTemplateMsg(core.GetConfigString(config, "system"), msg)
	if jsonOut {
		system = strings.TrimSpace(system + "\n\nAnswer with a single JSON object and nothing else.")
	}

	conv, history, err := recall(ctx, msg, config)
	if err != nil {
		return nil, fmt.Errorf("ai_prompt: %w", err)
	}
	resp, err := ask(ctx, config, msg, llm.ChatRequest{
		System:   system,
		Messages: append(history, llm.Message{Role: llm.RoleUser, Text: user}),
	}, func(ctx context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
		resp, err := chat(ctx, config, msg, req)
		// Keep only an answer that can be read; the error itself is reported
		// below, once the exchange is remembered.
		if err == nil && jsonOut && !isJSONObject(resp.Text) {
			resp.StopReason = llm.StopOther
		}
		return resp, err
	})
	if err != nil {
		return nil, fmt.Errorf("ai_prompt: %w", err)
	}
	if conv != nil {
		if err := conv.Append(ctx, user, strings.TrimSpace(resp.Text)); err != nil {
			return nil, fmt.Errorf("ai_prompt: %w", err)
		}
	}
	target := core.GetConfigString(config, "targetField")
	if !jsonOut {
		if target == "" {
			target = DefaultPromptField
		}
		msg.SetData(target, strings.TrimSpace(resp.Text))
	} else {
		obj, err := parseJSONObject(resp.Text)
		if err != nil {
			return nil, fmt.Errorf("ai_prompt: %w", err)
		}
		writeObject(msg, target, obj)
	}
	writeUsage(msg, config, resp)
	return msg, nil
}

// recall loads the node's conversation memory, when it has one: the
// conversation to extend once the model answers, and its earlier turns.
func recall(ctx context.Context, msg hermod.Message, config map[string]any) (*memory.Conversation, []llm.Message, error) {
	cfg, on, err := memory.Parse(config[memory.ConfigKey])
	if err != nil || !on {
		return nil, nil, err
	}
	conv, err := memory.Open(ctx, msg, cfg)
	if err != nil {
		return nil, nil, err
	}
	turns, err := conv.History(ctx)
	if err != nil {
		return nil, nil, err
	}
	history := make([]llm.Message, 0, len(turns)+1)
	for _, t := range turns {
		history = append(history, llm.Message{Role: llm.Role(t.Role), Text: t.Text})
	}
	return conv, history, nil
}

// parseJSONObject reads a model's JSON answer, tolerating a Markdown fence
// or text around the object.
func parseJSONObject(text string) (map[string]any, error) {
	s := strings.TrimSpace(text)
	var obj map[string]any
	if json.Unmarshal([]byte(s), &obj) == nil {
		return obj, nil
	}
	start, end := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if start >= 0 && end > start {
		if err := json.Unmarshal([]byte(s[start:end+1]), &obj); err == nil {
			return obj, nil
		}
	}
	excerpt := s
	if len(excerpt) > 200 {
		excerpt = excerpt[:200] + "..."
	}
	return nil, fmt.Errorf("the model did not answer with a JSON object: %q", excerpt)
}

func isJSONObject(text string) bool {
	_, err := parseJSONObject(text)
	return err == nil
}

// writeObject nests obj under target, or merges its keys when target is "".
func writeObject(msg hermod.Message, target string, obj map[string]any) {
	if target != "" {
		msg.SetData(target, obj)
		return
	}
	for k, v := range obj {
		msg.SetData(k, v)
	}
}
