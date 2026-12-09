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
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gsoultan/caduceus/redis"
)

// readBlock is how long one Read waits for a new entry before it answers
// that there is none.
const readBlock = time.Second

// callTimeout bounds a call whose context has no deadline, so a server that
// stops answering fails the call instead of holding it forever: the read
// timeout the source's earlier client applied to every call, which a Read
// waits for on top of its BLOCK.
const callTimeout = 3 * time.Second

// bounded is ctx with d as its deadline, unless it has one.
func bounded(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

// streamEntry is one stream entry: its ID and its field/value pairs.
type streamEntry struct {
	ID     string
	Values map[string]any
}

// newClient makes a client for the source's server. It connects on its first
// command.
func (s *RedisSource) newClient() (*redis.Client, error) {
	return redis.NewClient(&redis.Config{
		Address:  s.addr,
		Network:  "tcp",
		Password: s.password,
		Protocol: 3,
	})
}

// isBusyGroup reports whether err is Redis saying the consumer group exists,
// told by the reply's kind rather than its message.
func isBusyGroup(err error) bool {
	var re *redis.Error
	return errors.As(err, &re) && strings.EqualFold(re.Kind, "BUSYGROUP")
}

// streamEntries reads XREADGROUP's reply: nil when BLOCK ran out, otherwise
// each stream named with its entries, as a map over RESP3 and as an array of
// name and entries pairs over RESP2. It returns stream's entries.
func streamEntries(reply any, stream string) ([]streamEntry, error) {
	switch r := reply.(type) {
	case nil:
		return nil, nil
	case redis.Map:
		v, ok := r[stream]
		if !ok {
			return nil, nil
		}
		return parseEntries(v)
	case []any:
		for _, item := range r {
			pair, ok := item.([]any)
			if !ok || len(pair) != 2 {
				return nil, fmt.Errorf("a %T in the reply where a stream was expected", item)
			}
			if name, _ := pair[0].(string); name == stream {
				return parseEntries(pair[1])
			}
		}
		return nil, nil
	}
	return nil, fmt.Errorf("a %T reply to XREADGROUP", reply)
}

// parseEntries reads a list of entries, each an ID and its field/value pairs,
// as XRANGE, XREVRANGE and XREADGROUP answer. An entry deleted while it was
// pending has no fields: it is returned with none.
func parseEntries(v any) ([]streamEntry, error) {
	if v == nil {
		return nil, nil
	}
	list, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("a %T where stream entries were expected", v)
	}
	entries := make([]streamEntry, 0, len(list))
	for _, item := range list {
		e, err := parseEntry(item)
		if err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, nil
}

func parseEntry(item any) (streamEntry, error) {
	pair, ok := item.([]any)
	if !ok || len(pair) != 2 {
		return streamEntry{}, fmt.Errorf("a %T where a stream entry was expected", item)
	}
	id, ok := pair[0].(string)
	if !ok {
		return streamEntry{}, fmt.Errorf("a %T where a stream entry ID was expected", pair[0])
	}
	fields, _ := pair[1].([]any)
	if len(fields)%2 != 0 {
		return streamEntry{}, fmt.Errorf("stream entry %s has an odd number of fields", id)
	}
	values := make(map[string]any, len(fields)/2)
	for i := 0; i < len(fields); i += 2 {
		name, err := redis.String(fields[i])
		if err != nil {
			return streamEntry{}, fmt.Errorf("stream entry %s: %w", id, err)
		}
		value, err := redis.String(fields[i+1])
		if err != nil {
			return streamEntry{}, fmt.Errorf("stream entry %s: field %s: %w", id, name, err)
		}
		values[name] = value
	}
	return streamEntry{ID: id, Values: values}, nil
}

// keyType is TYPE's answer for key: "stream", "string", "none" and so on.
func keyType(ctx context.Context, c *redis.Client, key string) (string, error) {
	reply, err := c.Do(ctx, "TYPE", key)
	if err != nil {
		return "", err
	}
	return redis.String(reply)
}
