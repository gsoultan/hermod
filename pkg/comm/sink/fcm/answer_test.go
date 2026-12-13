// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package fcm

import (
	"context"
	"testing"

	"firebase.google.com/go/v4/messaging"
)

// namingClient answers a send with the message name FCM assigns.
type namingClient struct{ noSendClient }

func (namingClient) Send(context.Context, *messaging.Message) (string, error) {
	return "projects/p/messages/0:1700000000", nil
}

func (namingClient) SendEach(_ context.Context, ms []*messaging.Message) (*messaging.BatchResponse, error) {
	resp := &messaging.BatchResponse{SuccessCount: len(ms)}
	for range ms {
		resp.Responses = append(resp.Responses, &messaging.SendResponse{Success: true, MessageID: "projects/p/messages/x"})
	}
	return resp, nil
}

// TestWriteAnswerReportsTheMessageName: the answer carries the name FCM
// gave the message, which is what its delivery reports refer to.
func TestWriteAnswerReportsTheMessageName(t *testing.T) {
	sink := newTestSink(t, Config{Token: "device-1"})
	sink.setClientForTest(namingClient{})

	got, err := sink.WriteAnswer(t.Context(), testMessage())
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if got["message_id"] != "projects/p/messages/0:1700000000" || got["count"] != int64(1) {
		t.Fatalf("answer = %v, want message_id and count 1", got)
	}
}
