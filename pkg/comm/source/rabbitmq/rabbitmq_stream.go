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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/infra/ackwatermark"
	"github.com/rabbitmq/rabbitmq-stream-go-client/pkg/amqp"
	"github.com/rabbitmq/rabbitmq-stream-go-client/pkg/stream"
)

type RabbitMQStreamSource struct {
	env          *stream.Environment
	consumer     *stream.Consumer
	url          string
	stream       string
	consumerName string
	messages     chan hermod.Message
	errs         chan error
	mu           sync.Mutex
	lastOffset   int64
	// acked holds the offsets handed out and not yet all acknowledged. The
	// stored offset moves only through the acknowledged prefix.
	acked ackwatermark.Tracker
}

// messageID extracts a stable message identifier from an AMQP message. It uses
// the AMQP message-id property when the publisher provided one (normalizing the
// uint64/UUID/[]byte/string variants to a string) and falls back to a generated
// UUID so every message is uniquely traceable.
func messageID(amqpMsg *amqp.Message) string {
	if amqpMsg != nil && amqpMsg.Properties != nil && amqpMsg.Properties.MessageID != nil {
		if id := strings.TrimSpace(fmt.Sprintf("%v", amqpMsg.Properties.MessageID)); id != "" {
			return id
		}
	}
	return uuid.NewString()
}

func NewRabbitMQStreamSource(url string, streamName string, consumerName string) (*RabbitMQStreamSource, error) {
	return &RabbitMQStreamSource{
		url:          url,
		stream:       streamName,
		consumerName: consumerName,
		messages:     make(chan hermod.Message, 100),
		errs:         make(chan error, 1),
		lastOffset:   -1,
	}, nil
}

func (s *RabbitMQStreamSource) ensureConnected() error {
	if s.url == "" {
		return errors.New("rabbitmq stream url is not configured")
	}
	s.mu.Lock()
	if s.env != nil && !s.env.IsClosed() && s.consumer != nil {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	env, err := stream.NewEnvironment(stream.NewEnvironmentOptions().SetUri(s.url))
	if err != nil {
		return fmt.Errorf("failed to create RabbitMQ stream environment: %w", err)
	}

	handleMessages := func(consumerContext stream.ConsumerContext, amqpMsg *amqp.Message) {
		if amqpMsg == nil {
			return
		}

		hmsg := message.AcquireMessage()
		data := amqpMsg.GetData()
		hmsg.SetPayload(data)

		// Assign a unique, stable ID for tracing and idempotency. Prefer the
		// AMQP message-id when present; otherwise generate a UUID. Without an
		// ID, trace steps are keyed by an empty message ID and never surface
		// in the message-trace API/UI.
		hmsg.SetID(messageID(amqpMsg))

		if consumerContext.Consumer != nil {
			offset := consumerContext.Consumer.GetOffset()
			hmsg.SetMetadata("rabbitmq_stream_offset", strconv.FormatInt(offset, 10))
			s.noteEmitted(offset)
		}

		// Try to unmarshal JSON into Data() for dynamic structure
		var jsonData map[string]any
		if err := json.Unmarshal(data, &jsonData); err == nil {
			for k, v := range jsonData {
				hmsg.SetData(k, v)
			}
		} else if fixed := message.TryFixJSON(data); fixed != nil {
			if err := json.Unmarshal(fixed, &jsonData); err == nil {
				for k, v := range jsonData {
					hmsg.SetData(k, v)
				}
			} else {
				hmsg.SetAfter(data) // Fallback for non-JSON
			}
		} else {
			hmsg.SetAfter(data) // Fallback for non-JSON
		}

		s.messages <- hmsg
	}

	s.mu.Lock()
	lastOffset := s.lastOffset
	s.mu.Unlock()

	opts := stream.NewConsumerOptions().SetConsumerName(s.consumerName)
	if lastOffset >= 0 {
		opts.SetOffset(stream.OffsetSpecification{}.Offset(lastOffset + 1))
	} else {
		// If we have a consumer name, RabbitMQ will try to use the stored offset.
		// If not, we start from the last message.
		opts.SetOffset(stream.OffsetSpecification{}.Last())
	}

	consumer, err := env.NewConsumer(s.stream, handleMessages, opts)
	if err != nil {
		env.Close()
		return fmt.Errorf("failed to create RabbitMQ stream consumer: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.env != nil && !s.env.IsClosed() && s.consumer != nil {
		consumer.Close()
		env.Close()
		return nil
	}

	if s.consumer != nil {
		s.consumer.Close()
	}
	if s.env != nil {
		s.env.Close()
	}

	s.env = env
	s.consumer = consumer
	return nil
}

func (s *RabbitMQStreamSource) Read(ctx context.Context) (hermod.Message, error) {
	if err := s.ensureConnected(); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case msg := <-s.messages:
		return msg, nil
	case err := <-s.errs:
		s.mu.Lock()
		if s.env != nil {
			s.env.Close()
			s.env = nil
		}
		s.mu.Unlock()
		return nil, err
	}
}

func (s *RabbitMQStreamSource) Ack(ctx context.Context, msg hermod.Message) error {
	offset, ok := s.settle(msg)
	if !ok {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.consumer != nil {
		return s.consumer.StoreCustomOffset(offset)
	}
	return nil
}

// noteEmitted tracks an offset handed to the engine, in stream order.
func (s *RabbitMQStreamSource) noteEmitted(offset int64) {
	o := strconv.FormatInt(offset, 10)
	s.acked.Emitted(o, o)
}

// settle marks msg acknowledged and returns the offset to store, when the
// run of acknowledged messages from the oldest outstanding one moved. A later
// message acknowledged ahead of an earlier one moves nothing: storing its
// offset would make a restart skip the earlier one, still being retried or
// held by a paused workflow.
func (s *RabbitMQStreamSource) settle(msg hermod.Message) (int64, bool) {
	if msg == nil {
		return 0, false
	}
	o := msg.Metadata()["rabbitmq_stream_offset"]
	if o == "" {
		return 0, false
	}
	before := s.acked.Mark()
	s.acked.Ack(o)
	mark := s.acked.Mark()
	if mark == "" || mark == before {
		return 0, false
	}
	offset, err := strconv.ParseInt(mark, 10, 64)
	if err != nil {
		return 0, false
	}
	s.mu.Lock()
	s.lastOffset = offset
	s.mu.Unlock()
	return offset, true
}

func (s *RabbitMQStreamSource) Sample(ctx context.Context, table string) (hermod.Message, error) {
	env, err := stream.NewEnvironment(stream.NewEnvironmentOptions().SetUri(s.url))
	if err != nil {
		return nil, fmt.Errorf("sample connection failed: %w", err)
	}
	defer env.Close()

	var msg hermod.Message
	done := make(chan struct{})

	handleMessages := func(consumerContext stream.ConsumerContext, amqpMsg *amqp.Message) {
		if amqpMsg == nil {
			return
		}

		hmsg := message.AcquireMessage()
		data := amqpMsg.GetData()
		hmsg.SetPayload(data)
		hmsg.SetID(messageID(amqpMsg))

		var jsonData map[string]any
		if err := json.Unmarshal(data, &jsonData); err == nil {
			for k, v := range jsonData {
				hmsg.SetData(k, v)
			}
		} else {
			hmsg.SetAfter(data)
		}
		msg = hmsg
		close(done)
	}

	consumer, err := env.NewConsumer(s.stream, handleMessages, stream.NewConsumerOptions().SetOffset(stream.OffsetSpecification{}.Last()))
	if err != nil {
		return nil, fmt.Errorf("sample consumer failed: %w", err)
	}
	defer consumer.Close()

	select {
	case <-done:
		return msg, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(2 * time.Second):
		return nil, errors.New("sample timeout: no messages found")
	}
}

func (s *RabbitMQStreamSource) Ping(ctx context.Context) error {
	if s.url == "" {
		return errors.New("rabbitmq stream url is not configured")
	}
	s.mu.Lock()
	env := s.env
	s.mu.Unlock()

	if env != nil && !env.IsClosed() {
		return nil
	}

	// Just try to create environment and close it immediately
	env, err := stream.NewEnvironment(stream.NewEnvironmentOptions().SetUri(s.url))
	if err != nil {
		return fmt.Errorf("failed to dial RabbitMQ Stream for ping: %w", err)
	}
	env.Close()
	return nil
}

func (s *RabbitMQStreamSource) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.consumer != nil {
		s.consumer.Close()
		s.consumer = nil
	}
	if s.env != nil {
		s.env.Close()
		s.env = nil
	}
	return nil
}
