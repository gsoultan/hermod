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
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/rabbitmq/rabbitmq-stream-go-client/pkg/amqp"
)

func TestMessageID(t *testing.T) {
	tests := []struct {
		name    string
		msg     *amqp.Message
		want    string
		wantGen bool // expect a generated UUID instead of a fixed value
	}{
		{
			name:    "nil message generates uuid",
			msg:     nil,
			wantGen: true,
		},
		{
			name:    "nil properties generates uuid",
			msg:     &amqp.Message{},
			wantGen: true,
		},
		{
			name: "string message-id is preserved",
			msg:  &amqp.Message{Properties: &amqp.MessageProperties{MessageID: "abc-123"}},
			want: "abc-123",
		},
		{
			name: "numeric message-id is stringified",
			msg:  &amqp.Message{Properties: &amqp.MessageProperties{MessageID: uint64(42)}},
			want: "42",
		},
		{
			name:    "empty string message-id falls back to uuid",
			msg:     &amqp.Message{Properties: &amqp.MessageProperties{MessageID: ""}},
			wantGen: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := messageID(tc.msg)
			if got == "" {
				t.Fatalf("messageID returned empty string")
			}
			if tc.wantGen {
				if _, err := uuid.Parse(got); err != nil {
					t.Errorf("expected a generated UUID, got %q (%v)", got, err)
				}
				return
			}
			if got != tc.want {
				t.Errorf("messageID = %q; want %q", got, tc.want)
			}
		})
	}
}

// A stream consumer resumes from the offset it last stored. Ack used to store
// the offset of whichever message was acknowledged last, so a later message
// that went through ahead of an earlier one still being retried, or held by a
// paused workflow, moved the stored offset past it: a restart then skipped the
// earlier message for good. The offset now moves only through the prefix of
// messages that have all been acknowledged.
func TestTheStoredOffsetOnlyCoversAcknowledgedMessages(t *testing.T) {
	s, _ := NewRabbitMQStreamSource("", "orders", "hermod")
	for _, off := range []int64{10, 11, 12} {
		s.noteEmitted(off)
	}

	ack := func(off int64) (int64, bool) {
		t.Helper()
		msg := message.AcquireMessage()
		t.Cleanup(msg.Release)
		msg.SetMetadata("rabbitmq_stream_offset", strconv.FormatInt(off, 10))
		return s.settle(msg)
	}

	if off, ok := ack(12); ok {
		t.Fatalf("acknowledging 12 ahead of 10 and 11 stored %d", off)
	}
	if off, ok := ack(10); !ok || off != 10 {
		t.Fatalf("acknowledging 10 stored (%d, %v), want 10", off, ok)
	}
	if off, ok := ack(11); !ok || off != 12 {
		t.Fatalf("acknowledging 11 stored (%d, %v), want 12, the end of the acknowledged run", off, ok)
	}
	if s.lastOffset != 12 {
		t.Errorf("a reconnect would resume after %d, want after 12", s.lastOffset)
	}
}

// A message the consumer never saw (a sample, or one from before a restart
// whose tracking was lost) cannot move the stored offset.
func TestAnUntrackedAckDoesNotMoveTheOffset(t *testing.T) {
	s, _ := NewRabbitMQStreamSource("", "orders", "hermod")
	msg := message.AcquireMessage()
	t.Cleanup(msg.Release)
	msg.SetMetadata("rabbitmq_stream_offset", "99")
	if off, ok := s.settle(msg); ok {
		t.Fatalf("an untracked ack stored %d", off)
	}
}
