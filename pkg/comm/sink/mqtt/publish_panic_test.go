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
	"strings"
	"testing"

	paho "github.com/eclipse/paho.mqtt.golang"

	"github.com/gsoultan/hermod/pkg/comm/message"
)

// openClient is a connected client whose publishes hand back panickingToken.
type openClient struct{ paho.Client }

func (openClient) IsConnectionOpen() bool { return true }
func (openClient) Publish(string, byte, bool, any) paho.Token {
	return panickingToken{}
}

type panickingToken struct{ paho.Token }

func (panickingToken) Wait() bool { panic("a bug in the client's publish") }

// The publish is waited on by a goroutine of its own, so the write can give
// up when its context does. A panic there ended the process and every
// workflow on it. It must be this write's error instead.
func TestAPanicWaitingOnAPublishIsTheWritesError(t *testing.T) {
	s := &Sink{client: openClient{}, topic: "t"}
	msg := message.AcquireMessage()
	defer msg.Release()
	msg.SetPayload([]byte("x"))

	err := s.Write(t.Context(), msg)
	if err == nil || !strings.Contains(err.Error(), "panic") {
		t.Fatalf("Write returned %v, want the panic as its error", err)
	}
}
