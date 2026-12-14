// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package panmail

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/gsoultan/hermod"
	sdk "github.com/gsoultan/panmail-sdk"
)

// pushPlatforms maps the config's platform to the gateway's.
var pushPlatforms = map[string]sdk.PushPlatform{
	"":        "",
	"android": sdk.PushPlatformAndroid,
	"ios":     sdk.PushPlatformIOS,
	"web":     sdk.PushPlatformWeb,
}

// pushPlan is a push sink's message, checked once when the sink is built.
type pushPlan struct {
	cfg      PushConfig
	platform choice[sdk.PushPlatform]
	priority choice[string]
	ttl      choice[time.Duration]
	data     fieldTemplates
}

// newPushPlan refuses a push configuration that could never send, so the
// mistake is found at save rather than on the first message.
func newPushPlan(cfg PushConfig) (*pushPlan, error) {
	cfg.Tokens = nonBlank(cfg.Tokens)
	targets := 0
	for _, set := range []bool{len(cfg.Tokens) > 0, strings.TrimSpace(cfg.Topic) != "", strings.TrimSpace(cfg.Condition) != ""} {
		if set {
			targets++
		}
	}
	if targets != 1 {
		return nil, errors.New("panmail sink: a push needs exactly one target — device tokens, a topic or a condition")
	}
	platform, err := newChoice("push platform", cfg.Platform, parsePlatform)
	if err != nil {
		return nil, err
	}
	priority, err := newChoice("android priority", cfg.AndroidPriority, parsePriority)
	if err != nil {
		return nil, err
	}
	ttl, err := newChoice("push ttl", cfg.TTL, parseTTL)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.Title) == "" && strings.TrimSpace(cfg.Body) == "" && strings.TrimSpace(cfg.DataJSON) == "" {
		return nil, errors.New("panmail sink: a push needs a title, a body or data, or there is nothing to deliver")
	}
	data, err := parseFieldTemplates("push data", cfg.DataJSON)
	if err != nil {
		return nil, err
	}
	fields := map[string]string{
		"push topic": cfg.Topic, "push condition": cfg.Condition, "push title": cfg.Title,
		"push body": cfg.Body, "push image url": cfg.ImageURL, "push sound": cfg.Sound,
		"android channel": cfg.AndroidChannelID, "collapse key": cfg.CollapseKey,
		"recipient id": cfg.RecipientID,
	}
	for i, token := range cfg.Tokens {
		fields[fmt.Sprintf("device token %d", i+1)] = token
	}
	if err := checkTemplates(fields); err != nil {
		return nil, err
	}
	return &pushPlan{cfg: cfg, platform: platform, priority: priority, ttl: ttl, data: data}, nil
}

// composePush renders the push for one message.
func (s *Sink) composePush(msg hermod.Message, providerID string, metadata map[string]string) (pushOut, error) {
	p := s.push
	data := renderData(msg)

	push := sdk.Push{ProviderID: providerID, Metadata: metadata}
	var err error
	if push.AndroidPriority, err = p.priority.resolve(s, data); err != nil {
		return pushOut{}, err
	}
	if push.TTL, err = p.ttl.resolve(s, data); err != nil {
		return pushOut{}, err
	}
	field := func(name, tmpl string) string {
		if err != nil {
			return ""
		}
		var rendered string
		rendered, err = s.render(name, tmpl, data)
		return strings.TrimSpace(rendered)
	}
	push.Title = field("push title", p.cfg.Title)
	push.Body = field("push body", p.cfg.Body)
	push.ImageURL = field("push image url", p.cfg.ImageURL)
	push.Sound = field("push sound", p.cfg.Sound)
	push.AndroidChannelID = field("android channel", p.cfg.AndroidChannelID)
	push.CollapseKey = field("collapse key", p.cfg.CollapseKey)
	push.RecipientID = field("recipient id", p.cfg.RecipientID)
	if err != nil {
		return pushOut{}, err
	}
	if push.Data, err = p.data.render(s, "push data", data); err != nil {
		return pushOut{}, err
	}

	if err := s.pushTarget(&push, data); err != nil {
		return pushOut{}, err
	}
	return pushOut{push: push}, nil
}

// pushTarget renders the push's one target.
//
// It goes through the required path: a push whose target rendered empty is
// refused, not sent to nobody — or worse, to a topic of "<no value>".
func (s *Sink) pushTarget(push *sdk.Push, data map[string]any) error {
	p := s.push
	platform, err := p.platform.resolve(s, data)
	if err != nil {
		return err
	}
	switch {
	case len(p.cfg.Tokens) > 0:
		tokens, err := s.renderRecipients("device token", p.cfg.Tokens, data)
		if err != nil {
			return err
		}
		tokens = withoutNoValue(tokens)
		if len(tokens) == 0 {
			return errors.New("panmail sink: the device token templates rendered no token for this message, so there is nothing to push to")
		}
		for _, token := range tokens {
			push.Devices = append(push.Devices, sdk.PushDevice{Token: token, Platform: platform})
		}
	case strings.TrimSpace(p.cfg.Topic) != "":
		push.Topic, err = s.renderRequired("push topic", p.cfg.Topic, data)
	default:
		push.Condition, err = s.renderRequired("push condition", p.cfg.Condition, data)
	}
	return err
}

// pushOut is one push.
type pushOut struct{ push sdk.Push }

func (p pushOut) send(ctx context.Context, client *sdk.Client, key string) (sent, error) {
	push := p.push
	push.IdempotencyKey = key
	result, err := client.SendPush(ctx, push)
	out := sent{messageID: result.MessageID, duplicate: result.Duplicate}
	for _, d := range result.Deliveries {
		out.deliveries = append(out.deliveries, Delivery{
			ID: d.ID, Target: d.TargetDisplay, Platform: string(d.Platform), Outcome: string(d.Outcome),
			ErrorCode: d.ErrorCode, ErrorMessage: d.ErrorMessage,
		})
	}
	return out, err
}

func (p pushOut) identity(write func(string)) { writeJSON(write, p.push) }

func (pushOut) keyPrefix() string { return "panmail-push:" }

func (p pushOut) gatewayKey(key string) (string, bool) { return channelGatewayKey(p.keyPrefix(), key) }

func (pushOut) keyRequired() bool { return true }

func (pushOut) noun() string { return "push" }

// parsePlatform reads a push platform.
func parsePlatform(v string) (sdk.PushPlatform, error) {
	platform, ok := pushPlatforms[strings.ToLower(v)]
	if !ok {
		return "", fmt.Errorf("push platform %q is not android, ios or web", v)
	}
	return platform, nil
}

// parsePriority reads an Android priority.
func parsePriority(v string) (string, error) {
	switch v = strings.ToLower(v); v {
	case "", "normal", "high":
		return v, nil
	}
	return "", fmt.Errorf("android priority %q is not normal or high", v)
}

// maxTTLSeconds keeps a number of seconds inside a time.Duration.
const maxTTLSeconds = math.MaxInt64 / int64(time.Second)

// parseTTL reads a push TTL: a Go duration such as 1h, or a bare number of
// seconds, which is how a row usually holds one.
func parseTTL(v string) (time.Duration, error) {
	if v == "" {
		return 0, nil
	}
	ttl, err := time.ParseDuration(v)
	if err != nil {
		seconds, nerr := strconv.ParseInt(v, 10, 64)
		if nerr != nil || seconds > maxTTLSeconds {
			return 0, fmt.Errorf("push ttl %q is not a duration such as 1h or a number of seconds", v)
		}
		ttl = time.Duration(seconds) * time.Second
	}
	if ttl < 0 || ttl%time.Second != 0 {
		return 0, fmt.Errorf("a push ttl is whole seconds, not %v", ttl)
	}
	return ttl, nil
}

// nonBlank drops blank entries, so a list the form saved as "" is no list.
func nonBlank(in []string) []string {
	out := in[:0:0]
	for _, v := range in {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}

// withoutNoValue drops what text/template writes for a missing key.
func withoutNoValue(in []string) []string {
	out := in[:0:0]
	for _, v := range in {
		if v != noValue {
			out = append(out, v)
		}
	}
	return out
}
