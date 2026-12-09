// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package state

import (
	"context"
	"errors"
	"time"

	"github.com/gsoultan/caduceus/redis"
	"github.com/gsoultan/hermod"
)

// redisCallTimeout bounds a call whose context has no deadline, so a server
// that stops answering fails the call instead of holding it forever. It is
// the read timeout the store's earlier client applied to every call.
const redisCallTimeout = 3 * time.Second

// defaultRedisAddr is where the store connects when no address is configured,
// as it always has.
const defaultRedisAddr = "localhost:6379"

type RedisStateStore struct {
	client *redis.Client
	prefix string
	ttl    time.Duration
}

// NewRedisStateStore makes a store over a Redis client. It connects on the
// first call.
func NewRedisStateStore(addr, password string, db int, prefix string, ttl time.Duration) (hermod.StateStore, error) {
	if addr == "" {
		addr = defaultRedisAddr
	}
	client, err := redis.NewClient(&redis.Config{
		Address:  addr,
		Network:  "tcp",
		Password: password,
		DB:       db,
		Protocol: 3,
	})
	if err != nil {
		return nil, err
	}
	return &RedisStateStore{client: client, prefix: prefix, ttl: ttl}, nil
}

// Get returns a key's value, or no value and no error for a key that is not set.
func (s *RedisStateStore) Get(ctx context.Context, key string) ([]byte, error) {
	ctx, cancel := bounded(ctx)
	defer cancel()
	val, err := s.client.Get(ctx, s.prefix+key)
	if errors.Is(err, redis.ErrNil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return []byte(val), nil
}

func (s *RedisStateStore) Set(ctx context.Context, key string, value []byte) error {
	ctx, cancel := bounded(ctx)
	defer cancel()
	return s.client.Set(ctx, s.prefix+key, value, s.ttl)
}

func (s *RedisStateStore) Delete(ctx context.Context, key string) error {
	ctx, cancel := bounded(ctx)
	defer cancel()
	_, err := s.client.Del(ctx, s.prefix+key)
	return err
}

// bounded is ctx with redisCallTimeout as its deadline, unless it has one.
func bounded(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, redisCallTimeout)
}
