// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package telegram

import (
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// WriteAnswer is Write that also returns what Telegram answered — the
// message id is what editMessageText and deleteMessage need later — so a sink
// that continues after its write can pass it on for a later step to store.
var _ hermod.AnsweringSink = (*TelegramSink)(nil)

func TestWriteAnswerReturnsTelegramsAnswer(t *testing.T) {
	srv := fakeBotAPI(t, map[string]string{"sendMessage": `{"ok":true,"result":{"message_id":321,"date":1765600000,"message_thread_id":7,"chat":{"id":-1004,"type":"supergroup"}}}`}, nil)
	s := NewTelegramSink("123:abc", "-1004", nil)
	s.SetBaseURL(srv.URL)
	msg := message.AcquireMessage()
	defer message.ReleaseMessage(msg)
	msg.SetPayload([]byte("hello"))
	got, err := s.WriteAnswer(t.Context(), msg)
	if err != nil {
		t.Fatalf("WriteAnswer: %v", err)
	}
	want := map[string]any{"channel": "telegram", "message_id": "321", "chat_id": "-1004", "thread_id": "7", "date": int64(1765600000)}
	for key, v := range want {
		if got[key] != v {
			t.Errorf("%s = %#v, want %#v", key, got[key], v)
		}
	}
}

func TestWriteAnswerReportsARefusal(t *testing.T) {
	srv := fakeBotAPI(t, map[string]string{"sendMessage": `{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`}, nil)
	s := NewTelegramSink("123:abc", "5", nil)
	s.SetBaseURL(srv.URL)
	msg := message.AcquireMessage()
	defer message.ReleaseMessage(msg)
	msg.SetPayload([]byte("hello"))
	if _, err := s.WriteAnswer(t.Context(), msg); err == nil {
		t.Fatal("WriteAnswer succeeded on a refusal")
	}
}
