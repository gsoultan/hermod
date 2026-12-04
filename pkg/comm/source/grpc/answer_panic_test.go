// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package grpcsource

import (
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"

	"github.com/gsoultan/hermod/pkg/comm/source/grpc/proto"
)

// sentResponses is a publish stream that records what is sent on it.
type sentResponses struct {
	grpc.BidiStreamingServer[proto.PublishRequest, proto.PublishResponse]
	mu   sync.Mutex
	sent []*proto.PublishResponse
}

func (s *sentResponses) Send(resp *proto.PublishResponse) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, resp)
	return nil
}

// Each record's answer is sent by a goroutine of its own. A panic there —
// here, an answer with nothing to wait on — ended the process and every
// workflow on it. The caller must hear that the answer was lost, as pending.
func TestAPanicAnsweringARecordIsAnsweredPending(t *testing.T) {
	stream := &sentResponses{}
	p := &publishSession{ctx: t.Context(), stream: stream}

	p.answer("rec-1", nil, time.Second)

	stream.mu.Lock()
	defer stream.mu.Unlock()
	if len(stream.sent) != 1 {
		t.Fatalf("sent %d responses, want 1", len(stream.sent))
	}
	got := stream.sent[0]
	if got.GetId() != "rec-1" || got.GetStatus() != "pending" || !strings.Contains(got.GetError(), "panic") {
		t.Errorf("sent %v, want rec-1 pending with the panic as its error", got)
	}
}
