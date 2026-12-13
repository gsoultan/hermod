// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package pulsar

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"
	"github.com/gsoultan/hermod"
)

type PulsarSink struct {
	client    pulsar.Client
	producer  pulsar.Producer
	formatter hermod.Formatter
	url       string
	topic     string
	token     string
	mu        sync.Mutex
}

func NewPulsarSink(url string, topic string, token string, formatter hermod.Formatter) (*PulsarSink, error) {
	return &PulsarSink{
		url:       url,
		topic:     topic,
		token:     token,
		formatter: formatter,
	}, nil
}

func (s *PulsarSink) ensureConnected(ctx context.Context) error {
	s.mu.Lock()
	if s.client != nil && s.producer != nil {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	opts := pulsar.ClientOptions{
		URL: s.url,
	}
	// Without these the client uses its own defaults (5s connect, 30s
	// operation) regardless of the caller's deadline, so a readiness Ping with
	// a two-second budget still blocks for tens of seconds against an
	// unreachable broker.
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining > 0 {
			opts.ConnectionTimeout = remaining
			opts.OperationTimeout = remaining
		}
	}
	if s.token != "" {
		opts.Authentication = pulsar.NewAuthenticationToken(s.token)
	}

	client, err := pulsar.NewClient(opts)
	if err != nil {
		return fmt.Errorf("failed to create pulsar client: %w", err)
	}

	producer, err := client.CreateProducer(pulsar.ProducerOptions{
		Topic: s.topic,
	})
	if err != nil {
		client.Close()
		return fmt.Errorf("failed to create pulsar producer: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil && s.producer != nil {
		producer.Close()
		client.Close()
		return nil
	}

	s.client = client
	s.producer = producer
	return nil
}

func (s *PulsarSink) Write(ctx context.Context, msg hermod.Message) error {
	if msg == nil {
		return nil
	}
	if err := s.ensureConnected(ctx); err != nil {
		return err
	}

	var data []byte
	var err error

	if s.formatter != nil {
		data, err = s.formatter.Format(msg)
	} else {
		data = msg.Payload()
	}

	if err != nil {
		return fmt.Errorf("failed to format message: %w", err)
	}

	id, err := s.producer.Send(ctx, &pulsar.ProducerMessage{
		Payload: data,
		Key:     msg.ID(),
	})
	if err != nil {
		return fmt.Errorf("failed to send message to pulsar: %w", err)
	}
	if answer := hermod.AnswerTo(ctx); answer != nil && id != nil {
		answer.Set("message_id", id.String())
	}

	return nil
}

func (s *PulsarSink) Ping(ctx context.Context) error {
	return s.ensureConnected(ctx)
}

func (s *PulsarSink) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.producer != nil {
		s.producer.Close()
	}
	if s.client != nil {
		s.client.Close()
	}
	return nil
}
