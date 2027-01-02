// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
)

// SchemaFallback serves structured output on a platform that hosts models of
// many vendors, where some enforce a response schema and the others refuse
// the request with 400 and no better explanation. It asks natively first. When
// that is refused it asks again with the schema in the system prompt, and
// remembers the model so that later calls go straight there.
//
// The zero value is ready to use, and is safe for concurrent use.
type SchemaFallback struct {
	prompted sync.Map
}

// Chat sends req through send, falling back as the type describes.
func (f *SchemaFallback) Chat(ctx context.Context, req ChatRequest, send func(context.Context, ChatRequest) (ChatResponse, error)) (ChatResponse, error) {
	if req.ResponseSchema == nil {
		return send(ctx, req)
	}
	if _, known := f.prompted.Load(req.Model); !known {
		resp, err := send(ctx, req)
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadRequest {
			return resp, err
		}
	}
	schema, err := json.Marshal(req.ResponseSchema)
	if err != nil {
		return ChatResponse{}, fmt.Errorf("encode the response schema: %w", err)
	}
	plain := req
	plain.ResponseSchema = nil
	plain.System = strings.TrimSpace(req.System + "\n\nRespond with only a JSON object that matches this JSON Schema:\n" + string(schema))
	resp, err := send(ctx, plain)
	if err == nil {
		f.prompted.Store(req.Model, true)
	}
	return resp, err
}
