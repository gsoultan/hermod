// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package framing cuts the byte stream a device sends into records. A serial
// port or a socket delivers bytes in whatever chunks it likes; a framer keeps
// what it has seen until a whole record is there.
package framing

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"

	pb "github.com/gsoultan/hermod/pkg/agent/proto"
)

// DefaultMaxRecordBytes is used when the settings leave the limit at zero.
const DefaultMaxRecordBytes = 64 << 10

// MaxRecordBytesLimit is the largest record limit settings may ask for: a
// record has to fit, with room to spare, in one message to Hermod, which
// refuses messages over 4 MiB.
const MaxRecordBytesLimit = 1 << 20

// Framer turns chunks of bytes into records. It is not safe for concurrent
// use; each connection gets its own.
type Framer interface {
	// Feed takes the next chunk and returns the records it completed. Each
	// record is a copy the caller may keep; the slice holding them is reused
	// by the next call to Feed or Idle.
	Feed(p []byte) [][]byte
	// Idle is called when the line has been quiet for the idle gap. Only
	// idle-gap framing returns a record from it.
	Idle() [][]byte
	// Oversize counts records dropped for being longer than the limit.
	Oversize() uint64
}

// New builds the framer the settings describe. Nil settings mean one record
// per line.
func New(f *pb.Framing) (Framer, error) {
	if f == nil {
		f = &pb.Framing{}
	}
	limit := int(f.GetMaxRecordBytes())
	if limit == 0 {
		limit = DefaultMaxRecordBytes
	}
	if limit > MaxRecordBytesLimit {
		return nil, fmt.Errorf("framing: a record may be at most %d bytes", MaxRecordBytesLimit)
	}
	build, ok := builders[f.GetKind()]
	if !ok {
		return nil, fmt.Errorf("framing: unknown framing kind %d", f.GetKind())
	}
	return build(f, base{max: limit})
}

var builders = map[pb.FramingKind]func(*pb.Framing, base) (Framer, error){
	pb.FramingKind_FRAMING_KIND_UNSPECIFIED:   newLine,
	pb.FramingKind_FRAMING_KIND_LINE:          newLine,
	pb.FramingKind_FRAMING_KIND_DELIMITER:     newDelimiter,
	pb.FramingKind_FRAMING_KIND_FIXED_LENGTH:  newFixed,
	pb.FramingKind_FRAMING_KIND_START_END:     newStartEnd,
	pb.FramingKind_FRAMING_KIND_LENGTH_PREFIX: newPrefix,
	pb.FramingKind_FRAMING_KIND_IDLE_GAP:      newIdle,
}

func newLine(_ *pb.Framing, b base) (Framer, error) { return &lineFramer{base: b}, nil }

func newDelimiter(f *pb.Framing, b base) (Framer, error) {
	if len(f.GetDelimiter()) == 0 {
		return nil, errors.New("framing: delimiter framing needs delimiter bytes")
	}
	return &delimFramer{base: b, delim: bytes.Clone(f.GetDelimiter())}, nil
}

func newFixed(f *pb.Framing, b base) (Framer, error) {
	if f.GetLength() == 0 || int(f.GetLength()) > b.max {
		return nil, fmt.Errorf("framing: fixed length must be 1 to %d bytes", b.max)
	}
	return &fixedFramer{base: b, n: int(f.GetLength())}, nil
}

func newStartEnd(f *pb.Framing, b base) (Framer, error) {
	if len(f.GetStartBytes()) == 0 || len(f.GetEndBytes()) == 0 {
		return nil, errors.New("framing: start-end framing needs start and end bytes")
	}
	return &startEndFramer{base: b, start: bytes.Clone(f.GetStartBytes()), end: bytes.Clone(f.GetEndBytes())}, nil
}

func newPrefix(f *pb.Framing, b base) (Framer, error) {
	ps := int(f.GetPrefixSize())
	if ps != 1 && ps != 2 && ps != 4 {
		return nil, errors.New("framing: length prefix must be 1, 2 or 4 bytes")
	}
	return &prefixFramer{base: b, size: ps}, nil
}

func newIdle(f *pb.Framing, b base) (Framer, error) {
	if f.GetIdleMs() == 0 {
		return nil, errors.New("framing: idle-gap framing needs an idle time")
	}
	return &idleFramer{base: b}, nil
}

// base holds what every framer shares: the pending bytes, the size limit and
// the count of records dropped for exceeding it.
//
// Framing runs on every byte a device sends, so it is written not to make
// garbage: pending bytes are consumed by moving an offset and compacted once
// per chunk (cutting n records from a chunk used to copy the rest of it n
// times), the slice of records Feed returns is reused, and the records
// themselves are carved from a shared slab rather than allocated one by one.
type base struct {
	buf      []byte
	off      int // pending bytes are buf[off:]
	max      int
	oversize uint64
	out      [][]byte
	slab     []byte
}

func (b *base) Oversize() uint64 { return b.oversize }
func (b *base) Idle() [][]byte   { return nil }

// begin starts a Feed: the returned records are reset and p joins what is
// pending.
func (b *base) begin(p []byte) {
	clear(b.out)
	b.out = b.out[:0]
	b.buf = append(b.buf, p...)
}

// end finishes a Feed, moving what is still pending to the front of the
// buffer, and returns the records.
func (b *base) end() [][]byte {
	switch {
	case b.off == len(b.buf):
		b.buf = b.buf[:0]
	case b.off > 0:
		b.buf = append(b.buf[:0], b.buf[b.off:]...)
	}
	b.off = 0
	// A record near the limit can leave a large buffer behind; give it back
	// once it is empty rather than holding it for the life of the device.
	if len(b.buf) == 0 && cap(b.buf) > 2*b.max+maxChunk {
		b.buf = nil
	}
	return b.out
}

// maxChunk is the largest read the reader makes, so a buffer up to the limit
// plus one chunk is the normal working size.
const maxChunk = 4096

func (b *base) pending() []byte { return b.buf[b.off:] }

// consume drops the first n pending bytes.
func (b *base) consume(n int) { b.off += n }

// take adds a copy of rec to the records when it is within the limit, and
// counts it otherwise. Empty records are dropped silently: they are line
// noise, not readings.
func (b *base) take(rec []byte) {
	switch {
	case len(rec) == 0:
	case len(rec) > b.max:
		b.oversize++
	default:
		b.out = append(b.out, b.own(rec))
	}
}

// slabSize is how much record space is allocated at once. A record larger
// than a quarter of it gets its own allocation.
const slabSize = 8 << 10

// own copies rec into the slab. Each record's slice is capped at its length,
// so an append by whoever holds it can never write into the next record.
func (b *base) own(rec []byte) []byte {
	if len(rec) > slabSize/4 {
		return append([]byte(nil), rec...)
	}
	if cap(b.slab)-len(b.slab) < len(rec) {
		b.slab = make([]byte, 0, slabSize)
	}
	start := len(b.slab)
	b.slab = append(b.slab, rec...)
	return b.slab[start:len(b.slab):len(b.slab)]
}

type lineFramer struct {
	base
	afterCR    bool
	discarding bool
}

func (l *lineFramer) Feed(p []byte) [][]byte {
	clear(l.out)
	l.out = l.out[:0]
	for len(p) > 0 {
		if l.afterCR && p[0] == '\n' {
			l.afterCR = false
			p = p[1:]
			continue
		}
		l.afterCR = false
		j := bytes.IndexAny(p, "\r\n")
		run := p
		if j >= 0 {
			run = p[:j]
		}
		if !l.discarding {
			if len(l.buf)+len(run) > l.max {
				l.oversize++
				l.discarding = true
				l.buf = l.buf[:0]
			} else {
				l.buf = append(l.buf, run...)
			}
		}
		if j < 0 {
			break
		}
		if !l.discarding {
			l.take(l.buf)
		}
		l.discarding = false
		l.buf = l.buf[:0]
		l.afterCR = p[j] == '\r'
		p = p[j+1:]
	}
	return l.out
}

type delimFramer struct {
	base
	delim      []byte
	discarding bool
}

func (d *delimFramer) Feed(p []byte) [][]byte {
	d.begin(p)
	for {
		pend := d.pending()
		i := bytes.Index(pend, d.delim)
		if i < 0 {
			d.trimUnterminated()
			return d.end()
		}
		if !d.discarding {
			d.take(pend[:i])
		}
		d.discarding = false
		d.consume(i + len(d.delim))
	}
}

// trimUnterminated stops a record with no delimiter in sight from growing
// past the limit. It keeps the bytes that could be the start of a delimiter
// split across chunks.
func (d *delimFramer) trimUnterminated() {
	n := len(d.pending())
	if n <= d.max+len(d.delim) {
		return
	}
	if !d.discarding {
		d.oversize++
		d.discarding = true
	}
	d.consume(n - (len(d.delim) - 1))
}

type fixedFramer struct {
	base
	n int
}

func (f *fixedFramer) Feed(p []byte) [][]byte {
	f.begin(p)
	for pend := f.pending(); len(pend) >= f.n; pend = f.pending() {
		f.take(pend[:f.n])
		f.consume(f.n)
	}
	return f.end()
}

type startEndFramer struct {
	base
	start, end []byte
	inside     bool
}

func (s *startEndFramer) Feed(p []byte) [][]byte {
	s.begin(p)
	for {
		pend := s.pending()
		if !s.inside {
			i := bytes.Index(pend, s.start)
			if i < 0 {
				s.consume(max(0, len(pend)-(len(s.start)-1)))
				return s.base.end()
			}
			s.consume(i + len(s.start))
			s.inside = true
			pend = s.pending()
		}
		e := bytes.Index(pend, s.end)
		// Another start before the end means the record in progress was
		// noise; begin again from the new start.
		if r := bytes.Index(pend, s.start); r >= 0 && (e < 0 || r < e) {
			s.consume(r + len(s.start))
			continue
		}
		if e < 0 {
			if len(pend) > s.max+len(s.end) {
				s.oversize++
				s.inside = false
				s.consume(len(pend))
			}
			return s.base.end()
		}
		s.take(pend[:e])
		s.consume(e + len(s.end))
		s.inside = false
	}
}

type prefixFramer struct {
	base
	size int
	need int  // payload length of the record being read
	have bool // the length prefix of the current record has been read
	skip int  // bytes still to throw away from an oversize record
}

func (l *prefixFramer) Feed(p []byte) [][]byte {
	l.begin(p)
	for {
		if l.skip > 0 {
			n := min(l.skip, len(l.pending()))
			l.consume(n)
			l.skip -= n
			if l.skip > 0 {
				return l.end()
			}
		}
		if !l.have {
			pend := l.pending()
			if len(pend) < l.size {
				return l.end()
			}
			n := l.readPrefix(pend)
			l.consume(l.size)
			if n > l.max {
				l.oversize++
				l.skip = n
				continue
			}
			l.need, l.have = n, true
		}
		pend := l.pending()
		if len(pend) < l.need {
			return l.end()
		}
		l.take(pend[:l.need])
		l.consume(l.need)
		l.have = false
	}
}

func (l *prefixFramer) readPrefix(b []byte) int {
	switch l.size {
	case 1:
		return int(b[0])
	case 2:
		return int(binary.BigEndian.Uint16(b))
	default:
		return int(binary.BigEndian.Uint32(b))
	}
}

type idleFramer struct {
	base
	discarding bool
}

func (i *idleFramer) Feed(p []byte) [][]byte {
	if i.discarding {
		return nil
	}
	i.buf = append(i.buf, p...)
	if len(i.buf) > i.max {
		i.oversize++
		i.discarding = true
		i.buf = i.buf[:0]
	}
	return nil
}

func (i *idleFramer) Idle() [][]byte {
	clear(i.out)
	i.out = i.out[:0]
	i.take(i.buf)
	i.buf = i.buf[:0]
	i.discarding = false
	return i.out
}
