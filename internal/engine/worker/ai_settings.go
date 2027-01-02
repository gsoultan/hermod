// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/gsoultan/hermod/pkg/llm/connections"
)

// maxAISettingsBytes bounds the answer: a vhost's connections, at most
// connections.MaxConnections of them.
const maxAISettingsBytes = 2 << 20

// AISettings reads a vhost's AI connections and data residency rule from the
// control plane, which makes the worker's storage an aiconnection.Remote.
// Anything but a readable answer is an error, and no AI call is made on an
// error: the rule that was not read may forbid it. See
// internal/aiconnection/transport/http.
func (c *WorkerAPIClient) AISettings(ctx context.Context, vhost string) (connections.Settings, error) {
	resp, err := c.doRequest(ctx, http.MethodGet, "/api/worker/vhosts/"+url.PathEscape(vhost)+"/ai/settings", nil)
	if err != nil {
		return connections.Settings{}, fmt.Errorf("reading the AI settings of vhost %q: %w", vhost, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return connections.Settings{}, fmt.Errorf("reading the AI settings of vhost %q: control plane answered %s", vhost, resp.Status)
	}
	var s connections.Settings
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAISettingsBytes)).Decode(&s); err != nil {
		return connections.Settings{}, fmt.Errorf("reading the AI settings of vhost %q: unreadable answer: %w", vhost, err)
	}
	return s, nil
}
