// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package redis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/gsoultan/caduceus/redis"
	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// RedisSource implements the hermod.Source interface for Redis Streams.
type RedisSource struct {
	addr     string
	password string
	stream   string
	group    string
	consumer string
	client   *redis.Client
	mu       sync.Mutex
}

func NewRedisSource(addr string, password string, stream string, group string) *RedisSource {
	return &RedisSource{
		addr:     addr,
		password: password,
		stream:   stream,
		group:    group,
		consumer: "hermod-consumer",
	}
}

func (s *RedisSource) init(ctx context.Context) error {
	s.mu.Lock()
	if s.client != nil {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	cl, err := s.newClient()
	if err != nil {
		return err
	}

	// Create the consumer group, and the stream with it, unless it exists.
	if _, err := cl.Do(ctx, "XGROUP", "CREATE", s.stream, s.group, "0", "MKSTREAM"); err != nil && !isBusyGroup(err) {
		cl.Close()
		return fmt.Errorf("failed to create redis consumer group: %w", err)
	}

	if err := cl.Ping(ctx); err != nil {
		cl.Close()
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil {
		cl.Close()
		return nil
	}
	s.client = cl
	return nil
}

func (s *RedisSource) Read(ctx context.Context) (hermod.Message, error) {
	ctx, cancel := bounded(ctx, readBlock+callTimeout)
	defer cancel()
	s.mu.Lock()
	client := s.client
	s.mu.Unlock()

	if client == nil {
		if err := s.init(ctx); err != nil {
			return nil, err
		}
		s.mu.Lock()
		client = s.client
		s.mu.Unlock()
	}

	reply, err := client.Do(ctx, "XREADGROUP", "GROUP", s.group, s.consumer,
		"COUNT", 1, "BLOCK", readBlock.Milliseconds(), "STREAMS", s.stream, ">")
	if err != nil {
		return nil, fmt.Errorf("failed to read from redis stream: %w", err)
	}
	entries, err := streamEntries(reply, s.stream)
	if err != nil {
		return nil, fmt.Errorf("failed to read from redis stream: %w", err)
	}
	if len(entries) == 0 {
		return nil, nil // No new data
	}

	xmsg := entries[0]
	msg := message.AcquireMessage()
	msg.SetID(xmsg.ID)
	applyStreamValues(msg, xmsg.Values)

	msg.SetMetadata("redis_stream", s.stream)
	msg.SetMetadata("redis_group", s.group)

	return msg, nil
}

// applyStreamValues populates a message's fields from a Redis stream entry so
// that downstream transformation/sink nodes can see the data as available
// fields. The common convention stores the JSON-encoded payload under a single
// "data" field; when that field is absent we expose every field/value pair so
// previews still surface usable fields regardless of the producer's layout.
func applyStreamValues(msg *message.DefaultMessage, values map[string]any) {
	if raw, ok := streamDataBytes(values["data"]); ok {
		msg.SetPayload(raw)
		var jsonData map[string]any
		if err := json.Unmarshal(raw, &jsonData); err == nil {
			for k, v := range jsonData {
				msg.SetData(k, v)
			}
		} else {
			msg.SetAfter(raw) // Fallback for non-JSON
		}
		return
	}

	// Fallback: surface arbitrary field/value pairs as top-level fields.
	for k, v := range values {
		msg.SetData(k, v)
	}
}

// streamDataBytes normalizes the Redis "data" field, which the client may
// return as either a string or a byte slice, into raw bytes.
func streamDataBytes(v any) ([]byte, bool) {
	switch d := v.(type) {
	case string:
		return []byte(d), true
	case []byte:
		return d, true
	default:
		return nil, false
	}
}

func (s *RedisSource) Ack(ctx context.Context, msg hermod.Message) error {
	ctx, cancel := bounded(ctx, callTimeout)
	defer cancel()
	if msg == nil {
		return nil
	}
	s.mu.Lock()
	client := s.client
	s.mu.Unlock()

	if client == nil {
		return errors.New("redis client not initialized")
	}
	_, err := client.Do(ctx, "XACK", s.stream, s.group, msg.ID())
	return err
}

func (s *RedisSource) IsReady(ctx context.Context) error {
	ctx, cancel := bounded(ctx, callTimeout)
	defer cancel()
	if err := s.Ping(ctx); err != nil {
		return fmt.Errorf("redis connection failed: %w", err)
	}

	s.mu.Lock()
	client := s.client
	s.mu.Unlock()

	if client == nil {
		c, err := s.newClient()
		if err != nil {
			return err
		}
		defer c.Close()
		client = c
	}

	// Check if stream exists
	exists, err := client.Exists(ctx, s.stream)
	if err != nil {
		return fmt.Errorf("failed to check redis stream '%s': %w", s.stream, err)
	}
	if exists == 0 {
		return fmt.Errorf("redis stream '%s' does not exist", s.stream)
	}

	// Check if it's actually a stream
	typeInfo, err := keyType(ctx, client, s.stream)
	if err != nil {
		return fmt.Errorf("failed to check redis key type for '%s': %w", s.stream, err)
	}
	if typeInfo != "stream" {
		return fmt.Errorf("redis key '%s' exists but is not a stream (type is '%s')", s.stream, typeInfo)
	}

	return nil
}

func (s *RedisSource) Ping(ctx context.Context) error {
	ctx, cancel := bounded(ctx, callTimeout)
	defer cancel()
	s.mu.Lock()
	client := s.client
	s.mu.Unlock()

	if client == nil {
		c, err := s.newClient()
		if err != nil {
			return err
		}
		defer c.Close()
		client = c
	}
	return client.Ping(ctx)
}

func (s *RedisSource) Sample(ctx context.Context, table string) (hermod.Message, error) {
	ctx, cancel := bounded(ctx, callTimeout)
	defer cancel()
	s.mu.Lock()
	client := s.client
	s.mu.Unlock()

	if client == nil {
		if err := s.init(ctx); err != nil {
			return nil, err
		}
		s.mu.Lock()
		client = s.client
		s.mu.Unlock()
	}

	// Use XRevRange to get the latest message from the stream without affecting consumer groups
	reply, err := client.Do(ctx, "XREVRANGE", s.stream, "+", "-", "COUNT", 1)
	if err != nil {
		return nil, fmt.Errorf("failed to peek redis stream: %w", err)
	}
	msgs, err := parseEntries(reply)
	if err != nil {
		return nil, fmt.Errorf("failed to peek redis stream: %w", err)
	}

	if len(msgs) == 0 {
		return nil, errors.New("redis stream is empty")
	}

	xmsg := msgs[0]
	msg := message.AcquireMessage()
	msg.SetID(xmsg.ID)
	applyStreamValues(msg, xmsg.Values)

	msg.SetMetadata("redis_stream", s.stream)
	msg.SetMetadata("sample", "true")

	return msg, nil
}

func (s *RedisSource) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.client != nil {
		s.client.Close()
		s.client = nil
	}
	return nil
}
