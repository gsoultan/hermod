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

// Channel is what the gateway delivers a message as.
type Channel string

const (
	// ChannelEmail sends each message as one email. It is the default, so a
	// sink saved before channels existed keeps sending what it always sent.
	ChannelEmail Channel = "email"

	// ChannelPush sends each message as one FCM push notification, through
	// the gateway's PushService.
	ChannelPush Channel = "push"

	// ChannelWhatsApp sends each message as one approved WhatsApp template,
	// to one number or several, through the gateway's WhatsAppService.
	ChannelWhatsApp Channel = "whatsapp"
)

// PushConfig is a push sink's message. Every string is a Go template over
// the message, as for email.
type PushConfig struct {
	// Tokens, Topic and Condition are the target: exactly one of the three is
	// set. A rendered token containing commas is split, so one column can carry
	// every device of a user.
	Tokens    []string
	Topic     string
	Condition string

	// Platform is what the tokens are for: android, ios or web. It is
	// reported back in delivery events, not sent to FCM, so it may be blank.
	// Like AndroidPriority and TTL it may be a template, checked per message.
	Platform string

	Title    string
	Body     string
	ImageURL string
	Sound    string

	AndroidChannelID string

	// AndroidPriority is "normal" or "high"; blank takes the provider's.
	AndroidPriority string

	// DataJSON is a JSON object rendered per message into the push's string
	// data. A value that is not a string is sent as its JSON text.
	DataJSON string

	CollapseKey string

	// RecipientID is yours — a user id — and comes back in every push
	// webhook.
	RecipientID string

	// TTL is how long FCM keeps trying: a Go duration in whole seconds, such
	// as 1h, or a bare number of seconds. Blank takes the provider's.
	TTL string
}

// WhatsAppConfig is a WhatsApp sink's message: an approved template of the
// sending number, with its values. Every string is a Go template.
type WhatsAppConfig struct {
	TemplateID string
	Language   string

	// To is the numbers, in international form. A rendered entry containing
	// commas is split.
	To []string

	// Name is the customer's name, sent with every number.
	Name string

	// Values fill the template's {{1}}, {{2}}… in order.
	Values []string

	// Mode is "direct" (the default) or "bulk", a single Qontak broadcast. It
	// may be a template, checked per message, like HeaderFormat.
	Mode string

	// SendName labels the send in the gateway, for finding it later.
	SendName string

	// HeaderFormat is IMAGE, VIDEO, DOCUMENT or TEXT, needed only with
	// HeaderParams: "url" and, for a document, "filename".
	HeaderFormat string
	HeaderParams map[string]string

	// ButtonsJSON is a JSON array of {"index","type","value"} objects, for a
	// template's buttons, rendered per message.
	ButtonsJSON string
}
