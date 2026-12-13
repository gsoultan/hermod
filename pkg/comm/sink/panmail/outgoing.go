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
	"fmt"
	"hash/fnv"

	sdk "github.com/gsoultan/panmail-sdk"
)

// outgoing is one rendered message on its way to the gateway, whichever
// channel it goes out on. The claim logic in Write is the same for every
// channel; what differs is what is sent, how its identity is hashed, and what
// the gateway does with a key.
type outgoing interface {
	// send hands the message to the gateway with key as its idempotency key,
	// or with none when key is empty.
	send(ctx context.Context, client *sdk.Client, key string) (sent, error)

	// identity writes what makes two messages the same send.
	identity(write func(string))

	// keyPrefix starts a derived key, naming the channel.
	keyPrefix() string

	// gatewayKey is the key to forward for a claim's key, and whether to
	// forward one at all.
	gatewayKey(key string) (string, bool)

	// keyRequired is true when the gateway refuses a send without a key. A
	// derived key is then forwarded even with duplicate suppression off, and
	// a retry after an unknown outcome is safe: the gateway answers it with
	// the first send.
	keyRequired() bool

	// noun names the send in an error: "send", "push".
	noun() string
}

// sent is what the gateway answered with.
type sent struct {
	messageID string
	// duplicate is the gateway answering with an earlier send of the same
	// key: nothing new went out.
	duplicate bool
	// suppressed is the local claim already being held: the gateway was not
	// asked.
	suppressed bool
	status     string
	deliveries []Delivery
}

// emailOut is one mail.
type emailOut struct{ mail sdk.Message }

func (e emailOut) send(ctx context.Context, client *sdk.Client, key string) (sent, error) {
	mail := e.mail
	mail.IdempotencyKey = key
	result, err := client.Send(ctx, mail)
	return sent{messageID: result.MessageID, status: string(result.Status)}, err
}

// identity is exactly what the email key was hashed from before channels
// existed. Changing it would change every key already derived, orphaning the
// claims in the store — and a message whose claim went missing is mailed twice.
func (e emailOut) identity(write func(string)) {
	write(lower(e.mail.From))
	for _, list := range [][]string{e.mail.To, e.mail.Cc, e.mail.Bcc} {
		for _, r := range list {
			write(lower(r))
		}
	}
	write(e.mail.Subject)
	write(e.mail.HTML)
	write(e.mail.Text)
	write(e.mail.TemplateID)
}

func (emailOut) keyPrefix() string { return "panmail:" }

func (emailOut) gatewayKey(key string) (string, bool) { return key, gatewayAcceptsKey(key) }

func (emailOut) keyRequired() bool { return false }

func (emailOut) noun() string { return "send" }

// maxChannelKeyLength is the gateway's bound on a push or WhatsApp key.
const maxChannelKeyLength = 200

// channelGatewayKey forwards a key the gateway takes, and a digest of one it
// would refuse. Push and WhatsApp require a key, so unlike email there is no
// leaving it out; the digest is stable, so a retry still finds the first send.
func channelGatewayKey(prefix, key string) (string, bool) {
	if len(key) <= maxChannelKeyLength && printableASCII(key) && key != "" {
		return key, true
	}
	h := fnv.New128a()
	_, _ = h.Write([]byte(key))
	return fmt.Sprintf("%s%x", prefix, h.Sum(nil)), true
}

// writeJSON writes v's JSON to the identity. encoding/json sorts map keys, so
// the same value always writes the same bytes.
func writeJSON(write func(string), v any) {
	encoded, err := json.Marshal(v)
	if err != nil {
		write(fmt.Sprintf("%#v", v))
		return
	}
	write(string(encoded))
}
