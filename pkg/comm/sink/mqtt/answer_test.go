// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mqtt

import (
	"os"
	"testing"

	paho "github.com/eclipse/paho.mqtt.golang"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

type ackingClient struct{ paho.Client }

func (ackingClient) IsConnectionOpen() bool { return true }
func (ackingClient) Publish(string, byte, bool, any) paho.Token {
	return ackedToken{}
}

type ackedToken struct{ paho.Token }

func (ackedToken) Wait() bool        { return true }
func (ackedToken) Error() error      { return nil }
func (ackedToken) MessageID() uint16 { return 7 }

// A sink that continues after its write passes on where the message went and
// the id the broker acknowledged it under.
func TestTheAnswerNamesTheTopicAndTheAcknowledgedID(t *testing.T) {
	s := &Sink{client: ackingClient{}, topic: "orders/1042", qos: 1}
	msg := message.AcquireMessage()
	defer msg.Release()
	msg.SetPayload([]byte(`{}`))

	answer, err := hermod.WriteWithAnswer(t.Context(), s, msg, true)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if answer["topic"] != "orders/1042" || answer["qos"] != 1 || answer["message_id"] != 7 {
		t.Errorf("answer = %v, want topic orders/1042, qos 1, message_id 7", answer)
	}
	if got := hermod.AnswerFieldOf(s); got != "published" {
		t.Errorf("AnswerField = %q, want published", got)
	}
}

// Against a real broker: QoS 0 has no acknowledgement, so no message_id.
func TestTheAnswerAgainstABroker(t *testing.T) {
	broker := os.Getenv("MQTT_BROKER")
	if os.Getenv("HERMOD_INTEGRATION") != "1" || broker == "" {
		t.Skip("integration: set HERMOD_INTEGRATION=1 and MQTT_BROKER to run")
	}
	for _, qos := range []string{"0", "1"} {
		s, err := New(map[string]string{"broker_url": broker, "topic": "hermod/answer", "qos": qos}, nil)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		msg := message.AcquireMessage()
		msg.SetPayload([]byte(`{}`))
		answer, err := hermod.WriteWithAnswer(t.Context(), s, msg, true)
		msg.Release()
		_ = s.Close()
		if err != nil {
			t.Fatalf("qos %s: write: %v", qos, err)
		}
		_, hasID := answer["message_id"]
		if answer["topic"] != "hermod/answer" || hasID != (qos == "1") {
			t.Errorf("qos %s: answer = %v", qos, answer)
		}
	}
}
