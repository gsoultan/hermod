// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package spool

import (
	"bufio"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"math"
)

// A record on disk is a frame: a 4-byte payload length, a 4-byte CRC-32C of
// the payload, then the payload. The CRC is what lets Open tell a torn tail —
// a crash in the middle of a write — from a whole record.
const frameHeader = 8

// maxPayload bounds what a length prefix may claim, so a corrupt length cannot
// make Open allocate gigabytes before the CRC check rejects the frame.
const maxPayload = 16 << 20

// payloadFixed is the payload's size without its three variable fields: seq,
// received time and the three length prefixes.
const payloadFixed = 8 + 8 + 2 + 2 + 4

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

var errBadFrame = errors.New("spool: bad frame")

// appendFrame encodes r onto dst in place: the payload is written straight
// after a header that is filled in once the payload's CRC is known, so a
// record is copied once, not twice.
func appendFrame(dst []byte, r *Record) ([]byte, error) {
	if len(r.DeviceID) > math.MaxUint16 || len(r.Port) > math.MaxUint16 {
		return dst, errors.New("spool: device id or port longer than 65535 bytes")
	}
	size := payloadFixed + len(r.DeviceID) + len(r.Port) + len(r.Raw)
	if size > maxPayload {
		return dst, errors.New("spool: record larger than 16 MiB")
	}
	start := len(dst)
	dst = append(dst, make([]byte, frameHeader)...) // no allocation: escapes nowhere
	dst = binary.BigEndian.AppendUint64(dst, r.Seq)
	dst = binary.BigEndian.AppendUint64(dst, uint64(r.ReceivedAt))
	dst = binary.BigEndian.AppendUint16(dst, uint16(len(r.DeviceID)))
	dst = append(dst, r.DeviceID...)
	dst = binary.BigEndian.AppendUint16(dst, uint16(len(r.Port)))
	dst = append(dst, r.Port...)
	dst = binary.BigEndian.AppendUint32(dst, uint32(len(r.Raw)))
	dst = append(dst, r.Raw...)
	p := dst[start+frameHeader:]
	binary.BigEndian.PutUint32(dst[start:], uint32(len(p)))
	binary.BigEndian.PutUint32(dst[start+4:], crc32.Checksum(p, castagnoli))
	return dst, nil
}

// slabSize is how much payload space a read takes at once. Records read
// together share it, so a batch of small records costs one allocation, not
// one each. A payload larger than a quarter of it gets its own.
const slabSize = 32 << 10

// maxNames bounds the interned device ids and ports. An agent has a handful
// of devices; the bound only matters if something goes wrong.
const maxNames = 256

// frameReader reads frames. It is owned by one goroutine at a time (the
// spool's lock), and reuses its buffers across reads.
type frameReader struct {
	r       *bufio.Reader
	scratch []byte
	slab    []byte
	names   map[string]string
	// reuse sends payloads to rslab, which each ReadInto starts over.
	reuse bool
	rslab []byte
	// hdr is a field, not a local: passed to io.ReadFull as a slice it
	// would escape, and cost an allocation per frame.
	hdr [frameHeader]byte
}

func newFrameReader(r io.Reader) *frameReader {
	return &frameReader{r: bufio.NewReaderSize(r, 32<<10), names: map[string]string{}}
}

// next reads one frame. It returns io.EOF at a clean end and errBadFrame for
// a partial or corrupt frame, along with the bytes consumed so callers can
// track offsets. With keep false the record's Raw, DeviceID and Port are left
// empty, for callers that only need the sequence number or the time.
func (fr *frameReader) next(keep bool) (Record, int64, error) {
	hdr := fr.hdr[:]
	if _, err := io.ReadFull(fr.r, hdr); err != nil {
		if errors.Is(err, io.EOF) {
			return Record{}, 0, io.EOF
		}
		return Record{}, 0, errBadFrame
	}
	n := binary.BigEndian.Uint32(hdr[:4])
	if n > maxPayload {
		return Record{}, 0, errBadFrame
	}
	if cap(fr.scratch) < int(n) {
		fr.scratch = make([]byte, n)
	}
	p := fr.scratch[:n]
	if _, err := io.ReadFull(fr.r, p); err != nil {
		return Record{}, 0, errBadFrame
	}
	if crc32.Checksum(p, castagnoli) != binary.BigEndian.Uint32(hdr[4:]) {
		return Record{}, 0, errBadFrame
	}
	rec, err := fr.decode(p, keep)
	return rec, frameHeader + int64(n), err
}

func (fr *frameReader) decode(p []byte, keep bool) (Record, error) {
	var rec Record
	if len(p) < payloadFixed {
		return rec, errBadFrame
	}
	rec.Seq = binary.BigEndian.Uint64(p[:8])
	rec.ReceivedAt = int64(binary.BigEndian.Uint64(p[8:16]))
	p = p[16:]
	dev, p, ok := field(p, 2)
	if !ok {
		return rec, errBadFrame
	}
	port, p, ok := field(p, 2)
	if !ok {
		return rec, errBadFrame
	}
	raw, p, ok := field(p, 4)
	if !ok || len(p) != 0 {
		return rec, errBadFrame
	}
	if keep {
		rec.DeviceID, rec.Port = fr.name(dev), fr.name(port)
		rec.Raw = fr.own(raw)
	}
	return rec, nil
}

// field splits a length-prefixed field off p.
func field(p []byte, prefix int) ([]byte, []byte, bool) {
	if len(p) < prefix {
		return nil, nil, false
	}
	var n int
	if prefix == 2 {
		n = int(binary.BigEndian.Uint16(p))
	} else {
		n = int(binary.BigEndian.Uint32(p))
	}
	p = p[prefix:]
	if n > len(p) {
		return nil, nil, false
	}
	return p[:n], p[n:], true
}

// name returns b as a string, the same string every time, so a device's id
// is allocated once and not once per record.
func (fr *frameReader) name(b []byte) string {
	if s, ok := fr.names[string(b)]; ok {
		return s
	}
	if len(fr.names) >= maxNames {
		clear(fr.names)
	}
	s := string(b)
	fr.names[s] = s
	return s
}

// own copies b into the slab. Each record gets a slice of its own, capped
// at its length so an append by its holder can never write into the next.
func (fr *frameReader) own(b []byte) []byte {
	if len(b) == 0 {
		return nil
	}
	if fr.reuse {
		start := len(fr.rslab)
		fr.rslab = append(fr.rslab, b...)
		return fr.rslab[start:len(fr.rslab):len(fr.rslab)]
	}
	if len(b) > slabSize/4 {
		return append([]byte(nil), b...)
	}
	if cap(fr.slab)-len(fr.slab) < len(b) {
		fr.slab = make([]byte, 0, slabSize)
	}
	start := len(fr.slab)
	fr.slab = append(fr.slab, b...)
	return fr.slab[start:len(fr.slab):len(fr.slab)]
}
