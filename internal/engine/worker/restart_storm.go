// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package worker

import (
	"sync"
	"time"
)

// A workflow restarted this many times inside restartStormWindow is in a
// restart storm. A config edit restarts a workflow once; six restarts in ten
// minutes is a sync that keeps seeing a change nobody made. At the 10-second
// sync interval a storm is raised a minute after it starts.
const (
	restartStormLimit  = 6
	restartStormWindow = 10 * time.Minute
)

// restartStorm counts config-change restarts per workflow and says when one is
// restarting too often to be anything but a bug. The zero value is ready to use.
//
// Memory is bounded: at most restartStormLimit times per workflow, and a
// workflow's entry goes when it stops running here (forget).
type restartStorm struct {
	mu       sync.Mutex
	seen     map[string][]time.Time
	reported map[string]time.Time
}

// note records a restart of id at now. It reports how many restarts fell in
// the window ending at now, and whether to raise the alarm: once when the limit
// is reached, then at most once per window while the storm lasts.
func (s *restartStorm) note(id string, now time.Time) (count int, alarm bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seen == nil {
		s.seen = map[string][]time.Time{}
		s.reported = map[string]time.Time{}
	}
	recent := withinWindow(append(s.seen[id], now), now)
	if len(recent) > restartStormLimit {
		recent = recent[len(recent)-restartStormLimit:]
	}
	s.seen[id] = recent
	if len(recent) < restartStormLimit {
		return len(recent), false
	}
	if last, ok := s.reported[id]; ok && now.Sub(last) < restartStormWindow {
		return len(recent), false
	}
	s.reported[id] = now
	return len(recent), true
}

// forget drops what is remembered about id.
func (s *restartStorm) forget(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.seen, id)
	delete(s.reported, id)
}

// withinWindow keeps the times no older than restartStormWindow before now.
func withinWindow(times []time.Time, now time.Time) []time.Time {
	kept := times[:0]
	for _, at := range times {
		if now.Sub(at) < restartStormWindow {
			kept = append(kept, at)
		}
	}
	return kept
}
