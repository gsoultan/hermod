// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package pebble

import "testing"

func TestCacheBytesFromEnv(t *testing.T) {
	tests := []struct {
		name string
		env  string
		want int64
	}{
		{"Unset", "", defaultCacheBytes},
		{"Valid", "64", 64 << 20},
		{"Invalid", "abc", defaultCacheBytes},
		{"Zero", "0", defaultCacheBytes},
		{"Negative", "-1", defaultCacheBytes},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HERMOD_PEBBLE_CACHE_MB", tc.env)
			if got := cacheBytesFromEnv(); got != tc.want {
				t.Fatalf("cacheBytesFromEnv() = %d; want %d", got, tc.want)
			}
		})
	}
}

// The store's off-heap footprint stays as small as it was on Pebble's own
// package: the same block cache, memtable, open-file and level-0 bounds.
// caduceus's driver defaults are larger (a 64 MiB cache, Pebble's 1000 open
// files), so each bound has to be set, and this holds it there.
func TestNewConfigBounds(t *testing.T) {
	t.Setenv("HERMOD_PEBBLE_CACHE_MB", "")
	c := newConfig("/var/lib/hermod")

	if c.Dir != "/var/lib/hermod" {
		t.Fatalf("Dir = %q", c.Dir)
	}
	if c.CacheSize != defaultCacheBytes {
		t.Fatalf("CacheSize = %d; want %d", c.CacheSize, defaultCacheBytes)
	}
	if c.MemTableSize != defaultMemTableBytes {
		t.Fatalf("MemTableSize = %d; want %d", c.MemTableSize, defaultMemTableBytes)
	}
	if c.MaxOpenFiles != defaultMaxOpenFiles {
		t.Fatalf("MaxOpenFiles = %d; want %d", c.MaxOpenFiles, defaultMaxOpenFiles)
	}
	if c.L0CompactionThreshold != defaultL0CompactionThreshold {
		t.Fatalf("L0CompactionThreshold = %d; want %d", c.L0CompactionThreshold, defaultL0CompactionThreshold)
	}
	if c.NoSync || c.DisableWAL || c.InMemory || c.ReadOnly {
		t.Fatalf("every write must still reach the disk before it returns: %+v", c)
	}
}
