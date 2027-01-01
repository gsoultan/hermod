// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package answers

import (
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCache_ExpiresAfterItsTTL(t *testing.T) {
	c := New(10, 1<<20)
	now := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	c.Put("k", Entry{Text: "answer"}, time.Hour)

	now = now.Add(time.Hour - time.Second)
	if e, ok := c.Get("k"); !ok || e.Text != "answer" {
		t.Fatalf("inside the ttl: %+v, %v", e, ok)
	}
	now = now.Add(time.Second)
	if e, ok := c.Get("k"); ok {
		t.Fatalf("at the ttl it was still served: %+v", e)
	}
	if c.Len() != 0 || c.bytes != 0 {
		t.Fatalf("an expired answer still takes room: %d entries, %d bytes", c.Len(), c.bytes)
	}
}

func TestCache_KeepsTheMostRecentlyUsed(t *testing.T) {
	c := New(2, 1<<20)
	c.Put("a", Entry{Text: "a"}, time.Hour)
	c.Put("b", Entry{Text: "b"}, time.Hour)
	c.Get("a")
	c.Put("c", Entry{Text: "c"}, time.Hour)
	if _, ok := c.Get("b"); ok {
		t.Fatal("the least recently used answer was kept")
	}
	for _, k := range []string{"a", "c"} {
		if _, ok := c.Get(k); !ok {
			t.Fatalf("%q was dropped", k)
		}
	}
}

func TestCache_IsBoundedInBytes(t *testing.T) {
	const limit = 10 << 10
	c := New(1000, limit)
	for i := range 100 {
		c.Put(strconv.Itoa(i), Entry{Text: strings.Repeat("x", 1<<10)}, time.Hour)
		if c.bytes > limit {
			t.Fatalf("holds %d bytes, over the limit of %d", c.bytes, limit)
		}
	}
	if c.Len() == 0 {
		t.Fatal("nothing was kept")
	}
	// Replacing an answer does not count it twice.
	before := c.bytes
	c.Put("99", Entry{Text: strings.Repeat("y", 1<<10)}, time.Hour)
	if c.bytes != before {
		t.Fatalf("replacing an answer moved the size from %d to %d", before, c.bytes)
	}
}

func TestCache_LeavesOutAnAnswerTooBigToKeep(t *testing.T) {
	c := New(10, 1<<30)
	c.Put("k", Entry{Text: strings.Repeat("x", MaxEntryBytes+1)}, time.Hour)
	if c.Len() != 0 {
		t.Fatal("an answer over MaxEntryBytes was kept")
	}
}

// A vector handed out is the caller's own: a later step that changes the
// message must not change what the next message is given.
func TestCache_VectorsAreCopies(t *testing.T) {
	c := New(10, 1<<20)
	v := []float32{1, 2}
	c.Put("k", Entry{Vector: v}, time.Hour)
	v[0] = 9
	first, _ := c.Get("k")
	first.Vector[1] = 9
	if again, _ := c.Get("k"); again.Vector[0] != 1 || again.Vector[1] != 2 {
		t.Fatalf("the kept vector changed: %v", again.Vector)
	}
}

func TestCache_ConcurrentUse(t *testing.T) {
	c := New(8, 1<<20)
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 200 {
				k := strconv.Itoa((g + i) % 16)
				c.Put(k, Entry{Text: k}, time.Hour)
				if e, ok := c.Get(k); ok && e.Text != k {
					t.Errorf("key %s answered %q", k, e.Text)
				}
			}
		})
	}
	wg.Wait()
}

func TestParse(t *testing.T) {
	cases := []struct {
		name    string
		config  map[string]any
		want    time.Duration
		on      bool
		wantErr bool
	}{
		{"off by default", map[string]any{}, 0, false, false},
		{"a ttl alone turns nothing on", map[string]any{"cacheTTL": "1h"}, 0, false, false},
		{"on with the default ttl", map[string]any{"cacheAnswers": true}, DefaultTTL, true, false},
		{"on as text, from an import", map[string]any{"cacheAnswers": "true", "cacheTTL": "30m"}, 30 * time.Minute, true, false},
		{"no unit", map[string]any{"cacheAnswers": true, "cacheTTL": "300"}, 0, false, true},
		{"zero", map[string]any{"cacheAnswers": true, "cacheTTL": "0s"}, 0, false, true},
		{"too long", map[string]any{"cacheAnswers": true, "cacheTTL": "169h"}, 0, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ttl, on, err := Parse(c.config)
			if (err != nil) != c.wantErr || ttl != c.want || on != c.on {
				t.Fatalf("Parse = %v, %v, %v", ttl, on, err)
			}
		})
	}
}
