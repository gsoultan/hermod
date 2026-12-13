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

package kafka

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// TestKafkaWriteAnswerReportsWhereTheRecordLanded: the answer is the
// broker's acknowledgement, the topic, partition and offset of the record.
// Two writes to one single-partition topic land at consecutive offsets.
//
//	HERMOD_INTEGRATION=1 KAFKA_BROKERS=127.0.0.1:9092 \
//	go test -tags=integration ./pkg/comm/sink/kafka/
func TestKafkaWriteAnswerReportsWhereTheRecordLanded(t *testing.T) {
	raw := os.Getenv("KAFKA_BROKERS")
	if os.Getenv("HERMOD_INTEGRATION") != "1" || raw == "" {
		t.Skip("integration: set HERMOD_INTEGRATION=1 and KAFKA_BROKERS to run")
	}
	topic := fmt.Sprintf("answer_%x", time.Now().UnixNano())
	sink := NewKafkaSink(strings.Split(raw, ","), topic, "", "", nil)
	t.Cleanup(func() { _ = sink.Close() })

	write := func(id string) map[string]any {
		msg := message.AcquireMessage()
		t.Cleanup(func() { message.ReleaseMessage(msg) })
		msg.SetID(id)
		msg.SetPayload([]byte(`{"n":1}`))
		got, err := sink.WriteAnswer(t.Context(), msg)
		if err != nil {
			t.Fatalf("write %s: %v", id, err)
		}
		return got
	}
	first, second := write("a"), write("b")

	if first["topic"] != topic || first["partition"] != int32(0) {
		t.Fatalf("first answer = %v, want topic %s partition 0", first, topic)
	}
	if second["offset"] != first["offset"].(int64)+1 {
		t.Fatalf("offsets %v then %v, want consecutive", first["offset"], second["offset"])
	}
}

var _ hermod.AnsweringSink = (*KafkaSink)(nil)
