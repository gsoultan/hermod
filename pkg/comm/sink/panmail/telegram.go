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
	"strconv"
	"strings"

	"github.com/gsoultan/hermod"
	sdk "github.com/gsoultan/panmail-sdk"
)

// telegramTypes maps the config's media type to the gateway's.
var telegramTypes = map[string]sdk.TelegramMediaType{
	"":          sdk.TelegramMediaText,
	"text":      sdk.TelegramMediaText,
	"photo":     sdk.TelegramMediaPhoto,
	"document":  sdk.TelegramMediaDocument,
	"video":     sdk.TelegramMediaVideo,
	"audio":     sdk.TelegramMediaAudio,
	"voice":     sdk.TelegramMediaVoice,
	"animation": sdk.TelegramMediaAnimation,
}

// telegramParseModes maps the config's parse mode to the gateway's.
var telegramParseModes = map[string]sdk.TelegramParseMode{
	"":           sdk.TelegramParsePlain,
	"plain":      sdk.TelegramParsePlain,
	"html":       sdk.TelegramParseHTML,
	"markdownv2": sdk.TelegramParseMarkdownV2,
}

// reservedTelegramKeyPrefix starts the keys the gateway makes for itself; it
// refuses one from a client.
const reservedTelegramKeyPrefix = "auto:"

// telegramButton is one button under a message, each part a template.
type telegramButton struct {
	Text         string `json:"text"`
	URL          string `json:"url"`
	CallbackData string `json:"callback_data"`
}

// telegramPlan is a Telegram sink's message, checked once when the sink is
// built.
type telegramPlan struct {
	cfg     TelegramConfig
	kind    choice[sdk.TelegramMediaType]
	parse   choice[sdk.TelegramParseMode]
	buttons [][]telegramButton
}

// newTelegramPlan refuses a Telegram configuration that could never send.
func newTelegramPlan(cfg TelegramConfig) (*telegramPlan, error) {
	cfg.ChatIDs = nonBlank(cfg.ChatIDs)
	if len(cfg.ChatIDs) == 0 {
		return nil, errors.New("panmail sink: a Telegram send needs at least one chat to send to")
	}
	kind, err := newChoice("Telegram type", cfg.Type, parseTelegramType)
	if err != nil {
		return nil, err
	}
	parse, err := newChoice("Telegram parse mode", cfg.ParseMode, parseTelegramParseMode)
	if err != nil {
		return nil, err
	}
	if kind.tmpl == "" {
		if err := checkTelegramContent(kind.value, cfg.Text, cfg.MediaURL, cfg.MediaID); err != nil {
			return nil, err
		}
	}

	var buttons [][]telegramButton
	if strings.TrimSpace(cfg.ButtonsJSON) != "" {
		if err := json.Unmarshal([]byte(cfg.ButtonsJSON), &buttons); err != nil {
			return nil, fmt.Errorf("panmail sink: the Telegram buttons must be a JSON array of rows, "+
				`each an array of {"text","url","callback_data"} objects: %w`, err)
		}
	}
	if err := checkTelegramTemplates(cfg, buttons); err != nil {
		return nil, err
	}
	return &telegramPlan{cfg: cfg, kind: kind, parse: parse, buttons: buttons}, nil
}

// checkTelegramContent refuses content the gateway would refuse for good: a
// text message without text, or a file without exactly one source.
func checkTelegramContent(kind sdk.TelegramMediaType, text, mediaURL, mediaID string) error {
	if kind == sdk.TelegramMediaText {
		if strings.TrimSpace(text) == "" {
			return errors.New("panmail sink: a Telegram text message needs text")
		}
		return nil
	}
	if (strings.TrimSpace(mediaURL) == "") == (strings.TrimSpace(mediaID) == "") {
		return errors.New("panmail sink: a Telegram file needs a media URL or a media id, not both")
	}
	return nil
}

// checkTelegramTemplates refuses a template field of a Telegram send that does
// not parse.
func checkTelegramTemplates(cfg TelegramConfig, buttons [][]telegramButton) error {
	fields := map[string]string{
		"Telegram chat name": cfg.ChatName, "Telegram text": cfg.Text,
		"Telegram media URL": cfg.MediaURL, "Telegram media id": cfg.MediaID,
		"Telegram send name": cfg.SendName,
	}
	for i, chat := range cfg.ChatIDs {
		fields[fmt.Sprintf("Telegram chat %d", i+1)] = chat
	}
	for r, row := range buttons {
		for i, b := range row {
			name := fmt.Sprintf("Telegram button %d.%d", r+1, i+1)
			fields[name+" text"] = b.Text
			fields[name+" url"] = b.URL
			fields[name+" callback data"] = b.CallbackData
		}
	}
	return checkTemplates(fields)
}

// composeTelegram renders the send for one message.
func (s *Sink) composeTelegram(msg hermod.Message, botID string, metadata map[string]string) (telegramOut, error) {
	p := s.telegram
	data := renderData(msg)

	send := sdk.Telegram{BotID: botID, Metadata: metadata}
	var err error
	if send.Content.Type, err = p.kind.resolve(s, data); err != nil {
		return telegramOut{}, err
	}
	if send.Content.ParseMode, err = p.parse.resolve(s, data); err != nil {
		return telegramOut{}, err
	}
	field := func(name, tmpl string) string {
		if err != nil {
			return ""
		}
		var rendered string
		rendered, err = s.render(name, tmpl, data)
		return normalChoice(rendered)
	}
	send.Name = field("Telegram send name", p.cfg.SendName)
	send.Content.Text = field("Telegram text", p.cfg.Text)
	// A text message carries no file, so a media field a row filled in for
	// another type is not sent with it.
	if send.Content.Type != sdk.TelegramMediaText {
		send.Content.MediaURL = field("Telegram media URL", p.cfg.MediaURL)
		send.Content.MediaID = field("Telegram media id", p.cfg.MediaID)
	}
	send.Content.Silent = p.cfg.Silent
	send.Content.ProtectContent = p.cfg.ProtectContent
	send.Content.DisableLinkPreview = p.cfg.DisableLinkPreview
	send.Content.Buttons = s.telegramButtons(field)
	chatName := field("Telegram chat name", p.cfg.ChatName)
	if err != nil {
		return telegramOut{}, err
	}
	if err := checkTelegramContent(send.Content.Type, send.Content.Text, send.Content.MediaURL, send.Content.MediaID); err != nil {
		return telegramOut{}, fmt.Errorf("%w, and this message rendered none", err)
	}

	chats, err := s.renderRecipients("Telegram chat", p.cfg.ChatIDs, data)
	if err != nil {
		return telegramOut{}, err
	}
	chats = withoutNoValue(chats)
	if len(chats) == 0 {
		return telegramOut{}, errors.New("panmail sink: the Telegram chat templates rendered no chat for this message, so there is nobody to send to")
	}
	for _, chat := range chats {
		send.Recipients = append(send.Recipients, sdk.TelegramRecipient{ChatID: chat, Name: chatName})
	}
	return telegramOut{msg: send}, nil
}

// telegramButtons renders the buttons. One whose text or target renders empty
// is left out, and so is a row left empty, so one set of buttons can serve
// rows that have a link and rows that do not: the gateway refuses a button
// without a target, and refuses it again on every retry.
func (s *Sink) telegramButtons(field func(name, tmpl string) string) [][]sdk.TelegramButton {
	var out [][]sdk.TelegramButton
	for r, row := range s.telegram.buttons {
		var rendered []sdk.TelegramButton
		for i, b := range row {
			name := fmt.Sprintf("Telegram button %d.%d", r+1, i+1)
			button := sdk.TelegramButton{
				Text:         field(name+" text", b.Text),
				URL:          field(name+" url", b.URL),
				CallbackData: field(name+" callback data", b.CallbackData),
			}
			if button.Text == "" || (button.URL == "") == (button.CallbackData == "") {
				continue
			}
			rendered = append(rendered, button)
		}
		if len(rendered) > 0 {
			out = append(out, rendered)
		}
	}
	return out
}

// parseTelegramType reads a Telegram media type.
func parseTelegramType(v string) (sdk.TelegramMediaType, error) {
	kind, ok := telegramTypes[strings.ToLower(v)]
	if !ok {
		return "", fmt.Errorf("the Telegram type %q is not text, photo, document, video, audio, voice or animation", v)
	}
	return kind, nil
}

// parseTelegramParseMode reads a Telegram parse mode.
func parseTelegramParseMode(v string) (sdk.TelegramParseMode, error) {
	mode, ok := telegramParseModes[strings.ToLower(v)]
	if !ok {
		return "", fmt.Errorf("the Telegram parse mode %q is not plain, html or markdownv2", v)
	}
	return mode, nil
}

// telegramOut is one bot message.
type telegramOut struct{ msg sdk.Telegram }

func (t telegramOut) send(ctx context.Context, client *sdk.Client, key string) (sent, error) {
	send := t.msg
	send.IdempotencyKey = key
	result, err := client.SendTelegram(ctx, send)
	out := sent{messageID: result.Message.ID, duplicate: result.Duplicate}
	for _, d := range result.Message.Deliveries {
		delivery := Delivery{ID: d.ID, Target: d.ChatID, Outcome: string(d.Outcome), ErrorMessage: d.ErrorMessage}
		if d.Failure != "" && d.Failure != sdk.TelegramFailureUnspecified {
			delivery.ErrorCode = string(d.Failure)
		}
		if d.TelegramMessageID != 0 {
			delivery.ProviderMessageID = strconv.FormatInt(d.TelegramMessageID, 10)
		}
		out.deliveries = append(out.deliveries, delivery)
	}
	return out, err
}

func (t telegramOut) identity(write func(string)) { writeJSON(write, t.msg) }

func (telegramOut) keyPrefix() string { return "panmail-telegram:" }

// gatewayKey also digests a key starting with "auto:", which the gateway keeps
// for its own keys and refuses from a client.
func (t telegramOut) gatewayKey(key string) (string, bool) {
	if strings.HasPrefix(key, reservedTelegramKeyPrefix) {
		return channelGatewayKey(t.keyPrefix(), "\x00"+key)
	}
	return channelGatewayKey(t.keyPrefix(), key)
}

func (telegramOut) keyRequired() bool { return true }

func (telegramOut) noun() string { return "Telegram send" }
