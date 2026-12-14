// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package nats

import (
	"context"
	"fmt"

	"sync"

	"github.com/gsoultan/hermod"
	"github.com/nats-io/nats.go"
)

// NatsJetStreamSink implements the hermod.Sink interface for NATS JetStream.
type NatsJetStreamSink struct {
	nc        *nats.Conn
	js        nats.JetStreamContext
	url       string
	opts      []nats.Option
	subject   string
	formatter hermod.Formatter
	mu        sync.Mutex
}

// NewNatsJetStreamSink creates a new NATS JetStream sink.
func NewNatsJetStreamSink(url string, subject string, username, password, token string, formatter hermod.Formatter) (*NatsJetStreamSink, error) {
	opts := []nats.Option{}
	if token != "" {
		opts = append(opts, nats.Token(token))
	} else if username != "" {
		opts = append(opts, nats.UserInfo(username, password))
	}

	return &NatsJetStreamSink{
		url:       url,
		opts:      opts,
		subject:   subject,
		formatter: formatter,
	}, nil
}

func (s *NatsJetStreamSink) ensureConnected(ctx context.Context) error {
	s.mu.Lock()
	if s.nc != nil && s.nc.IsConnected() {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	nc, err := nats.Connect(s.url, s.opts...)
	if err != nil {
		return fmt.Errorf("failed to connect to NATS: %w", err)
	}

	js, err := nc.JetStream()
	if err != nil {
		nc.Close()
		return fmt.Errorf("failed to create JetStream context: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.nc != nil && s.nc.IsConnected() {
		nc.Close()
		return nil
	}
	s.nc = nc
	s.js = js
	return nil
}

// Write publishes a message to NATS JetStream.
func (s *NatsJetStreamSink) Write(ctx context.Context, msg hermod.Message) error {
	if msg == nil {
		return nil
	}
	if err := s.ensureConnected(ctx); err != nil {
		return err
	}

	s.mu.Lock()
	js := s.js
	s.mu.Unlock()

	var data []byte
	var err error

	if s.formatter != nil {
		data, err = s.formatter.Format(msg)
	} else {
		// Fallback to Payload-only if no formatter provided
		data = msg.Payload()
	}

	if err != nil {
		return fmt.Errorf("failed to format message: %w", err)
	}

	ack, err := js.Publish(s.subject, data, nats.Context(ctx))
	if err != nil {
		return fmt.Errorf("failed to publish message to JetStream: %w", err)
	}
	if answer := hermod.AnswerTo(ctx); answer != nil {
		answer.Set("stream", ack.Stream)
		answer.Set("sequence", ack.Sequence)
		answer.Set("duplicate", ack.Duplicate)
	}

	return nil
}

// Ping checks if the NATS connection is alive.
func (s *NatsJetStreamSink) Ping(ctx context.Context) error {
	return s.ensureConnected(ctx)
}

// Close closes the NATS connection.
func (s *NatsJetStreamSink) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.nc != nil {
		s.nc.Close()
		s.nc = nil
	}
	return nil
}
