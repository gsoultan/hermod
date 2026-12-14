// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

//go:build integration

package rabbitmq

import "testing"

// TestRabbitMQWriteAnswerReportsTheConfirm: the answer says the broker
// confirmed the message and which routing key it went out on.
func TestRabbitMQWriteAnswerReportsTheConfirm(t *testing.T) {
	f := newRabbitSinkFixture(t)
	got, err := f.sink.WriteAnswer(t.Context(), rabbitMessage(t, "r-1", "Ada"))
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if got["confirmed"] != true || got["routing_key"] != f.queue {
		t.Fatalf("answer = %v, want confirmed and routing_key %s", got, f.queue)
	}
}
