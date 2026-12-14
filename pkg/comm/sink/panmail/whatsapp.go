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
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gsoultan/hermod"
	sdk "github.com/gsoultan/panmail-sdk"
)

// whatsAppModes maps the config's mode to the gateway's.
var whatsAppModes = map[string]sdk.WhatsAppMode{
	"":       sdk.WhatsAppModeDirect,
	"direct": sdk.WhatsAppModeDirect,
	"bulk":   sdk.WhatsAppModeBulk,
}

// whatsAppHeaderFormats are the template header formats the gateway knows.
var whatsAppHeaderFormats = []string{"", "IMAGE", "VIDEO", "DOCUMENT", "TEXT"}

// buttonTemplate is one template button, each part a template.
type buttonTemplate struct {
	Index string `json:"index"`
	Type  string `json:"type"`
	Value string `json:"value"`
}

// whatsAppPlan is a WhatsApp sink's message, checked once when the sink is
// built.
type whatsAppPlan struct {
	cfg        WhatsAppConfig
	mode       choice[sdk.WhatsAppMode]
	header     choice[string]
	headerKeys []string
	buttons    []buttonTemplate
}

// newWhatsAppPlan refuses a WhatsApp configuration that could never send.
func newWhatsAppPlan(cfg WhatsAppConfig) (*whatsAppPlan, error) {
	if strings.TrimSpace(cfg.TemplateID) == "" {
		return nil, errors.New("panmail sink: a WhatsApp send needs a template id — WhatsApp only " +
			"delivers approved templates to a customer who has not written first")
	}
	cfg.To = nonBlank(cfg.To)
	if len(cfg.To) == 0 {
		return nil, errors.New("panmail sink: a WhatsApp send needs at least one number to send to")
	}
	mode, err := newChoice("WhatsApp mode", cfg.Mode, parseWhatsAppMode)
	if err != nil {
		return nil, err
	}
	header, err := newChoice("WhatsApp header format", cfg.HeaderFormat, parseHeaderFormat)
	if err != nil {
		return nil, err
	}

	var buttons []buttonTemplate
	if strings.TrimSpace(cfg.ButtonsJSON) != "" {
		if err := json.Unmarshal([]byte(cfg.ButtonsJSON), &buttons); err != nil {
			return nil, fmt.Errorf("panmail sink: the WhatsApp buttons must be a JSON array of "+
				`{"index","type","value"} objects: %w`, err)
		}
	}

	if err := checkWhatsAppTemplates(cfg, buttons); err != nil {
		return nil, err
	}

	headerKeys := make([]string, 0, len(cfg.HeaderParams))
	for key := range cfg.HeaderParams {
		if strings.TrimSpace(key) != "" {
			headerKeys = append(headerKeys, key)
		}
	}
	slices.Sort(headerKeys)
	return &whatsAppPlan{cfg: cfg, mode: mode, header: header, headerKeys: headerKeys, buttons: buttons}, nil
}

// checkWhatsAppTemplates refuses a template field of a WhatsApp send that does
// not parse.
func checkWhatsAppTemplates(cfg WhatsAppConfig, buttons []buttonTemplate) error {
	fields := map[string]string{
		"WhatsApp template id": cfg.TemplateID, "WhatsApp language": cfg.Language,
		"WhatsApp name": cfg.Name, "WhatsApp send name": cfg.SendName,
	}
	for i, to := range cfg.To {
		fields[fmt.Sprintf("WhatsApp number %d", i+1)] = to
	}
	for i, v := range cfg.Values {
		fields[fmt.Sprintf("WhatsApp value {{%d}}", i+1)] = v
	}
	for key, v := range cfg.HeaderParams {
		fields["WhatsApp header "+key] = v
	}
	for i, b := range buttons {
		fields[fmt.Sprintf("WhatsApp button %d", i+1)] = b.Value
		fields[fmt.Sprintf("WhatsApp button %d index", i+1)] = b.Index
		fields[fmt.Sprintf("WhatsApp button %d type", i+1)] = b.Type
	}
	return checkTemplates(fields)
}

// composeWhatsApp renders the send for one message.
func (s *Sink) composeWhatsApp(msg hermod.Message, providerID string, metadata map[string]string) (whatsAppOut, error) {
	p := s.whatsApp
	data := renderData(msg)

	templateID, err := s.renderRequired("WhatsApp template id", p.cfg.TemplateID, data)
	if err != nil {
		return whatsAppOut{}, err
	}
	send := sdk.WhatsApp{ProviderID: providerID, TemplateID: templateID, Metadata: metadata}
	if send.Mode, err = p.mode.resolve(s, data); err != nil {
		return whatsAppOut{}, err
	}
	if send.HeaderFormat, err = p.header.resolve(s, data); err != nil {
		return whatsAppOut{}, err
	}
	field := func(name, tmpl string) string {
		if err != nil {
			return ""
		}
		var rendered string
		rendered, err = s.render(name, tmpl, data)
		return strings.TrimSpace(rendered)
	}
	send.Language = field("WhatsApp language", p.cfg.Language)
	send.Name = field("WhatsApp send name", p.cfg.SendName)
	// WhatsApp refuses a value with a line break, a tab or a run of spaces,
	// and the refusal is permanent — a retry sends the same value. Folding the
	// whitespace changes nothing a reader of the message sees.
	name := foldWhitespace(field("WhatsApp name", p.cfg.Name))
	values := make([]string, 0, len(p.cfg.Values))
	for i, v := range p.cfg.Values {
		values = append(values, foldWhitespace(field(fmt.Sprintf("WhatsApp value {{%d}}", i+1), v)))
	}
	// A template without a header has nowhere to put header values.
	for _, key := range p.headerKeys {
		if send.HeaderFormat == "" {
			break
		}
		send.HeaderParams = append(send.HeaderParams, sdk.WhatsAppHeaderParam{
			Key: key, Value: field("WhatsApp header "+key, p.cfg.HeaderParams[key]),
		})
	}
	send.Buttons = s.whatsAppButtons(field)
	if err != nil {
		return whatsAppOut{}, err
	}

	if send.Recipients, err = s.whatsAppRecipients(data, name, values); err != nil {
		return whatsAppOut{}, err
	}
	return whatsAppOut{msg: send}, nil
}

// whatsAppButtons renders the buttons. One whose value renders empty is left
// out, so a single list can serve every template a templated id picks: an empty
// value would be refused by the gateway, and refused again on every retry.
func (s *Sink) whatsAppButtons(field func(name, tmpl string) string) []sdk.WhatsAppButtonParam {
	var out []sdk.WhatsAppButtonParam
	for i, b := range s.whatsApp.buttons {
		name := fmt.Sprintf("WhatsApp button %d", i+1)
		value := normalChoice(field(name, b.Value))
		if value == "" {
			continue
		}
		out = append(out, sdk.WhatsAppButtonParam{
			Index: field(name+" index", b.Index),
			Type:  strings.ToLower(field(name+" type", b.Type)),
			Value: value,
		})
	}
	return out
}

// parseWhatsAppMode reads a WhatsApp send mode.
func parseWhatsAppMode(v string) (sdk.WhatsAppMode, error) {
	mode, ok := whatsAppModes[strings.ToLower(v)]
	if !ok {
		return "", fmt.Errorf("WhatsApp mode %q is not direct or bulk", v)
	}
	return mode, nil
}

// parseHeaderFormat reads a WhatsApp template header format.
func parseHeaderFormat(v string) (string, error) {
	v = strings.ToUpper(v)
	if !slices.Contains(whatsAppHeaderFormats, v) {
		return "", fmt.Errorf("WhatsApp header format %q is not IMAGE, VIDEO, DOCUMENT or TEXT", v)
	}
	return v, nil
}

// whatsAppRecipients renders the numbers, each sent the same name and values.
func (s *Sink) whatsAppRecipients(data map[string]any, name string, values []string) ([]sdk.WhatsAppRecipient, error) {
	numbers, err := s.renderRecipients("WhatsApp number", s.whatsApp.cfg.To, data)
	if err != nil {
		return nil, err
	}
	numbers = withoutNoValue(numbers)
	if len(numbers) == 0 {
		return nil, errors.New("panmail sink: the WhatsApp number templates rendered no number for this message, so there is nobody to send to")
	}
	out := make([]sdk.WhatsAppRecipient, 0, len(numbers))
	for _, number := range numbers {
		out = append(out, sdk.WhatsAppRecipient{Number: number, Name: name, Values: values})
	}
	return out, nil
}

// whatsAppOut is one template send.
type whatsAppOut struct{ msg sdk.WhatsApp }

func (w whatsAppOut) send(ctx context.Context, client *sdk.Client, key string) (sent, error) {
	send := w.msg
	send.IdempotencyKey = key
	result, err := client.SendWhatsApp(ctx, send)
	out := sent{messageID: result.Message.ID, duplicate: result.Duplicate, status: result.Message.BulkState}
	for _, d := range result.Message.Deliveries {
		out.deliveries = append(out.deliveries, Delivery{
			ID: d.ID, Target: d.ToNumber, Outcome: string(d.Outcome), Status: string(d.Status),
		})
	}
	return out, err
}

func (w whatsAppOut) identity(write func(string)) { writeJSON(write, w.msg) }

func (whatsAppOut) keyPrefix() string { return "panmail-whatsapp:" }

func (w whatsAppOut) gatewayKey(key string) (string, bool) {
	return channelGatewayKey(w.keyPrefix(), key)
}

func (whatsAppOut) keyRequired() bool { return true }

func (whatsAppOut) noun() string { return "WhatsApp send" }
