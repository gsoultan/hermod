// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package rabbitmq

import (
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/gsoultan/hermod/pkg/comm/guard"
)

// The consumer runs on a goroutine of its own. A panic there ended the
// process and every workflow on it; it must be held for Read instead. The
// panic here is a send on a closed channel, standing in for any bug on the
// consumer's path.
func TestAPanicOnTheConsumerIsHeldForRead(t *testing.T) {
	s, _ := NewRabbitMQQueueSource("amqp://unused", "q")
	close(s.messages)
	deliveries := make(chan amqp.Delivery, 1)
	deliveries <- amqp.Delivery{Body: []byte(`{"id":1}`)}

	go s.run(t.Context(), deliveries)

	select {
	case <-s.fault.Done():
		if !guard.IsPanic(s.fault.Err()) {
			t.Fatalf("held %v, want the panic", s.fault.Err())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the panic was not held for Read")
	}
}
