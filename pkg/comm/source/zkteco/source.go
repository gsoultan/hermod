// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package zkteco

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gsoultan/hermod"
)

// SourceConfig is what a ZKTeco ADMS source reads.
type SourceConfig struct {
	// Serials are the serial numbers of the clocks to accept. A clock not
	// listed by any source is refused.
	Serials []string
	// TimeZone is the IANA zone the clocks' wall clocks are in; UTC when
	// empty.
	TimeZone string
	// Names puts the user's name on each punch, from the user records the
	// clock uploads.
	Names bool
	// AllowFrom are the networks (CIDR) the clocks may send from; any when
	// empty.
	AllowFrom []string
}

// Source is a ZKTeco ADMS source: the punches the listed clocks push to the
// server's /iclock/ endpoint, as attendance JSON.
type Source struct {
	recv    *Receiver
	serials []string
	allow   []netip.Prefix
	loc     *time.Location
	names   bool

	chans   map[string]chan hermod.Message
	cases   []reflect.SelectCase // one per clock, then the context's
	reading atomic.Bool
	close   sync.Once
}

// NewSource builds a source on recv. It accepts the clocks at once, but takes
// a clock from another source reading it only when it starts reading itself.
func NewSource(recv *Receiver, cfg SourceConfig) (*Source, error) {
	s := &Source{recv: recv, names: cfg.Names}
	for _, sn := range cfg.Serials {
		if sn = strings.TrimSpace(sn); sn == "" {
			continue
		}
		if !validSerial.MatchString(sn) {
			return nil, fmt.Errorf("zkteco: serial number %q has characters a clock does not use", sn)
		}
		if !slices.Contains(s.serials, sn) {
			s.serials = append(s.serials, sn)
		}
	}
	if len(s.serials) == 0 {
		return nil, errors.New("zkteco: list the serial numbers of the clocks to accept")
	}
	loc, err := time.LoadLocation(cfg.TimeZone)
	if err != nil {
		return nil, fmt.Errorf("zkteco: unknown time zone %q", cfg.TimeZone)
	}
	s.loc = loc
	for _, n := range cfg.AllowFrom {
		if n = strings.TrimSpace(n); n == "" {
			continue
		}
		p, err := netip.ParsePrefix(n)
		if err != nil {
			return nil, fmt.Errorf("zkteco: %q is not a network such as 10.0.0.0/24", n)
		}
		s.allow = append(s.allow, p.Masked())
	}
	s.chans = recv.register(s)
	for _, sn := range s.serials {
		s.cases = append(s.cases, reflect.SelectCase{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(s.chans[sn])})
	}
	return s, nil
}

// ParseList reads a comma-separated list.
func ParseList(s string) []string {
	var out []string
	for v := range strings.SplitSeq(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// Read waits for the next punch from any of the clocks.
func (s *Source) Read(ctx context.Context) (hermod.Message, error) {
	if !s.reading.Swap(true) {
		for sn, ch := range s.chans {
			s.recv.paths.TakeOver(sn, ch)
		}
	}
	cases := append(slices.Clone(s.cases), reflect.SelectCase{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(ctx.Done())})
	i, v, ok := reflect.Select(cases)
	if i == len(s.cases) {
		return nil, ctx.Err()
	}
	if !ok {
		return nil, errors.New("zkteco: source closed")
	}
	msg, isMsg := v.Interface().(hermod.Message)
	if !isMsg {
		return nil, errors.New("zkteco: the receiver handed over something that is not a message")
	}
	return s.message(msg)
}

// message turns the punch the receiver handed over into attendance JSON in
// the source's zone.
func (s *Source) message(msg hermod.Message) (hermod.Message, error) {
	var a Attendance
	if err := json.Unmarshal(msg.Payload(), &a); err != nil {
		return nil, fmt.Errorf("zkteco: punch %q: %w", msg.ID(), err)
	}
	if s.names {
		a.Name = s.recv.name(a.DeviceSN, a.UserID)
	}
	body, err := a.Body(s.loc)
	if err != nil {
		return nil, err
	}
	payload, _ := json.Marshal(body) // strings and numbers only
	m, ok := msg.(interface {
		SetPayload([]byte)
		SetOperation(hermod.Operation)
		SetTable(string)
	})
	if !ok {
		return nil, fmt.Errorf("zkteco: punch %q cannot be filled in", msg.ID())
	}
	m.SetPayload(payload)
	m.SetOperation(hermod.OpCreate)
	m.SetTable(a.DeviceSN)
	return msg, nil
}

// Ack does nothing: the clock was answered when its upload was taken.
func (s *Source) Ack(context.Context, hermod.Message) error { return nil }

// Ping reports the source healthy; whether a clock is sending is the clock's
// matter.
func (s *Source) Ping(context.Context) error { return nil }

// Close stops accepting the clocks, unless another source has taken them
// over. It is safe to call twice.
func (s *Source) Close() error {
	s.close.Do(func() { s.recv.unregister(s) })
	return nil
}
