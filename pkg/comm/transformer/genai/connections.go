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
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/llm"
	"github.com/gsoultan/hermod/pkg/llm/connect"
	"github.com/gsoultan/hermod/pkg/llm/connections"
)

// Connections answers a vhost's saved AI connections and its data residency
// rule. It is asked for every provider an AI node builds, so it caches.
type Connections interface {
	AISettings(ctx context.Context, vhost string) (connections.Settings, error)
}

type connectionsBox struct{ c Connections }

var installedConnections atomic.Pointer[connectionsBox]

// SetConnections installs where AI nodes find their vhost's saved connections
// and its data residency rule; the registry reads both from storage. nil
// turns both off.
func SetConnections(c Connections) {
	if c == nil {
		installedConnections.Store(nil)
		return
	}
	installedConnections.Store(&connectionsBox{c: c})
}

// settingsTimeout bounds reading a vhost's settings, which a worker asks the
// control plane for.
const settingsTimeout = 10 * time.Second

// vhostSettings reads a vhost's connections and rule. It fails closed: a rule
// that cannot be read may be one that forbids the call.
func vhostSettings(vhost string) (connections.Settings, error) {
	b := installedConnections.Load()
	if b == nil {
		return connections.Settings{}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), settingsTimeout)
	defer cancel()
	s, err := b.c.AISettings(ctx, vhost)
	if err != nil {
		return connections.Settings{}, fmt.Errorf("the vhost's AI connections and data residency rule could not be read, so no AI call is made: %w", err)
	}
	return s, nil
}

// resolveSpec is a node's connection, or with prefix "fallback" its fallback:
// the saved one it names, else the one written in its own settings. The result
// has been checked against the vhost's data residency rule. An empty Kind
// means the node configures none.
func resolveSpec(config map[string]any, msg hermod.Message, prefix, vhost string, s connections.Settings) (connect.Spec, error) {
	name := setting(config, prefix, "connection")
	if name == "" {
		spec := connection(config, msg, prefix)
		if spec.Kind == "" {
			return spec, nil
		}
		return spec, s.Residency.Check(spec, "")
	}
	c, ok := s.Find(name)
	if !ok {
		return connect.Spec{}, fmt.Errorf("this vhost has no saved AI connection named %q", name)
	}
	spec := c.Spec()
	spec.APIKey, spec.AccessKeyID = resolveScoped(c.APIKey, msg), resolveScoped(c.AccessKeyID, msg)
	spec.Slots = sharedSlots(vhost, c)
	// Only the model is the node's to choose: the rest says where the key goes.
	if model := setting(config, prefix, "model"); model != "" {
		spec.Model = model
	}
	if err := s.Residency.Check(spec, c.DeclaredLocation); err != nil {
		return connect.Spec{}, fmt.Errorf("AI connection %q: %w", name, err)
	}
	if c.APIKey != "" && spec.APIKey == "" {
		return connect.Spec{}, fmt.Errorf("AI connection %q: its key, %s, is empty or missing from this vhost's secrets", name, c.APIKey)
	}
	return spec, nil
}

// CheckResidency refuses a provider the message's vhost may not send data to.
// It is for a step that calls an AI server without ProviderFor. Such a step
// cannot name a saved connection, so a server at an address an administrator
// declared a location for, on a saved connection, is taken to be there.
func CheckResidency(msg hermod.Message, spec connect.Spec) error {
	s, err := vhostSettings(messageVHost(msg))
	if err != nil {
		return err
	}
	return s.Residency.Check(spec, s.DeclaredAt(spec.BaseURL))
}

// maxSharedSlots bounds the limits kept for saved connections. Forgetting
// them all only lets calls in flight go uncounted until they end.
const maxSharedSlots = 1024

var (
	slotsMu sync.Mutex
	slots   = map[string]llm.Slots{}
)

// sharedSlots is the concurrency limit of one saved connection, shared by
// every node that uses it whatever model it asks for. A changed limit is a
// new one.
func sharedSlots(vhost string, c connections.Connection) llm.Slots {
	if c.MaxConcurrency <= 0 {
		return nil
	}
	key := vhost + "\x00" + c.Name + "\x00" + strconv.Itoa(c.MaxConcurrency)
	slotsMu.Lock()
	defer slotsMu.Unlock()
	if s, ok := slots[key]; ok {
		return s
	}
	if len(slots) >= maxSharedSlots {
		clear(slots)
	}
	s := llm.NewSlots(c.MaxConcurrency)
	slots[key] = s
	return s
}

// errNoModel is returned by TestConnection for a connection with no model.
var errNoModel = errors.New("choose a model to test the connection with")

// TestConnection sends one tiny request over c in vhost, as a node would,
// under rule: to know that the address, the key and the model work before a
// workflow relies on them. It is counted in the vhost's AI budget.
func TestConnection(ctx context.Context, msg hermod.Message, c connections.Connection, rule connections.Policy) (llm.ChatResponse, error) {
	s := connections.Settings{Residency: rule, Connections: []connections.Connection{c}}
	spec, err := resolveSpec(map[string]any{"connection": c.Name}, msg, "", messageVHost(msg), s)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	if spec.Model == "" {
		return llm.ChatResponse{}, errNoModel
	}
	once := llm.RetryPolicy{MaxAttempts: 1}
	spec.Retry = &once
	p, err := connect.Build(spec)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	p = llm.Chain(p, llm.WithObserver(observe), llm.WithBudget(installedBudget{}))
	ctx = llm.WithScope(ctx, llm.Scope{VHost: messageVHost(msg)})
	if e, ok := p.(llm.Embedder); ok && strings.Contains(strings.ToLower(spec.Model), "embed") {
		resp, err := e.Embed(ctx, llm.EmbedRequest{Model: spec.Model, Inputs: []string{"OK"}})
		return llm.ChatResponse{Provider: p.Name(), Model: spec.Model, Usage: resp.Usage}, err
	}
	return p.Chat(ctx, llm.ChatRequest{
		Model: spec.Model, MaxTokens: testMaxTokens,
		Messages: []llm.Message{{Role: llm.RoleUser, Text: "Reply with the word OK."}},
	})
}

// testMaxTokens bounds a test's answer. It leaves room for a model that
// reasons before it answers.
const testMaxTokens = 256
