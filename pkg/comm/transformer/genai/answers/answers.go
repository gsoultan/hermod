// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package answers keeps the answers of language models for a while, so an AI
// node asked the same thing again can repeat the answer instead of paying for
// it twice.
//
// Answers are kept in this process's memory and nowhere else: an answer can
// hold whatever the prompt did, and the state store, which every backend
// shares, expires nothing by itself. A restart empties the cache and each
// replica fills its own. It is bounded in entries, in bytes and in time, and
// drops the least recently used answer first.
package answers

import (
	"container/list"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gsoultan/hermod/pkg/comm/transformer/core"
)

// Config keys of a node that keeps its answers.
const (
	// EnabledKey turns the cache on for the node. It is off by default.
	EnabledKey = "cacheAnswers"
	// TTLKey is how long an answer is used again, such as "1h".
	TTLKey = "cacheTTL"
)

const (
	// DefaultTTL is used when the node turns the cache on and names no ttl.
	DefaultTTL = time.Hour
	// MaxTTL caps the ttl: a model and what it is asked about both change.
	MaxTTL = 7 * 24 * time.Hour
	// MaxEntryBytes is the largest answer kept.
	MaxEntryBytes = 256 << 10

	// entryOverhead is counted for each answer's key and bookkeeping.
	entryOverhead = 256
)

// Parse reads a node's cache settings. on is false when the node does not
// keep its answers.
func Parse(config map[string]any) (ttl time.Duration, on bool, err error) {
	switch v := config[EnabledKey].(type) {
	case bool:
		on = v
	case string:
		on = strings.EqualFold(strings.TrimSpace(v), "true")
	}
	if !on {
		return 0, false, nil
	}
	s := strings.TrimSpace(core.GetConfigString(config, TTLKey))
	if s == "" {
		return DefaultTTL, true, nil
	}
	ttl, err = time.ParseDuration(s)
	if err != nil || ttl <= 0 || ttl > MaxTTL {
		return 0, false, fmt.Errorf("%s must be a duration such as \"30m\" or \"24h\", at most %dh; got %q", TTLKey, int(MaxTTL.Hours()), s)
	}
	return ttl, true, nil
}

// Entry is one kept answer: a text, or an embedding's vector.
type Entry struct {
	Text     string
	Vector   []float32
	Provider string
	Model    string
}

func (e Entry) size() int64 {
	return int64(len(e.Text)+4*len(e.Vector)+len(e.Provider)+len(e.Model)) + entryOverhead
}

type item struct {
	key     string
	entry   Entry
	expires time.Time
}

// Cache holds answers by key. It is safe for concurrent use.
type Cache struct {
	maxEntries int
	maxBytes   int64
	now        func() time.Time

	mu    sync.Mutex
	items map[string]*list.Element
	// recent orders the items by use, the most recent first.
	recent *list.List
	bytes  int64
}

// New returns an empty cache bounded by a number of answers and their size.
func New(maxEntries int, maxBytes int64) *Cache {
	return &Cache{maxEntries: maxEntries, maxBytes: maxBytes, now: time.Now, items: map[string]*list.Element{}, recent: list.New()}
}

// Get returns the answer kept under key, unless it has expired.
func (c *Cache) Get(key string) (Entry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return Entry{}, false
	}
	it := itemOf(el)
	if !c.now().Before(it.expires) {
		c.remove(el)
		return Entry{}, false
	}
	c.recent.MoveToFront(el)
	e := it.entry
	e.Vector = slices.Clone(e.Vector)
	return e, true
}

// Put keeps e under key for ttl. An answer over MaxEntryBytes is not kept.
func (c *Cache) Put(key string, e Entry, ttl time.Duration) {
	if ttl <= 0 || e.size() > min(MaxEntryBytes, c.maxBytes) {
		return
	}
	e.Vector = slices.Clone(e.Vector)
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		c.remove(el)
	}
	c.items[key] = c.recent.PushFront(&item{key: key, entry: e, expires: c.now().Add(ttl)})
	c.bytes += e.size()
	for c.recent.Len() > c.maxEntries || c.bytes > c.maxBytes {
		c.remove(c.recent.Back())
	}
}

// Len is how many answers are held, expired ones not yet dropped included.
func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.recent.Len()
}

// itemOf is the item el holds: the list holds nothing else.
func itemOf(el *list.Element) *item {
	it, _ := el.Value.(*item)
	return it
}

func (c *Cache) remove(el *list.Element) {
	it := itemOf(el)
	c.recent.Remove(el)
	delete(c.items, it.key)
	c.bytes -= it.entry.size()
}
