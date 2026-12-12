// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package spool is hermod-agent's disk buffer. A device cannot resend a
// reading the agent missed, so every record is written here, synced, and kept
// until the Hermod server acknowledges it. Records carry a sequence number
// that increases by one per record and never repeats for one spool directory.
package spool

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Record is one framed reading from a device.
type Record struct {
	Seq        uint64
	DeviceID   string
	Port       string
	ReceivedAt int64 // nanoseconds since the Unix epoch, by the agent's clock
	Raw        []byte
}

// Options size the spool. Zero values take the defaults.
type Options struct {
	// MaxBytes caps the spool on disk. When an append takes it over, the
	// oldest segments are deleted and their unacknowledged records counted
	// as dropped. Default 1 GiB.
	MaxBytes int64
	// SegmentBytes is the size at which a new segment file is started.
	// Default 16 MiB.
	SegmentBytes int64
	// SyncEvery is the longest an acknowledgement waits before it is saved
	// to disk; default 1 s. Saving costs three syncs, so doing it for every
	// acknowledgement wears an SD card for nothing: the server remembers
	// what it acknowledged and repeats it when the agent reconnects. An
	// acknowledgement that deletes segments is saved at once, and Close and
	// Flush save whatever is pending.
	SyncEvery time.Duration
}

// Stats describes what the spool holds.
type Stats struct {
	LastSeq        uint64
	AckedSeq       uint64
	Waiting        uint64
	Bytes          int64
	OldestUnixNano int64 // received time of the oldest waiting record; 0 when none
	Dropped        uint64
}

// Spool is safe for concurrent use.
type Spool struct {
	mu      sync.Mutex
	dir     string
	opt     Options
	segs    []*segment
	active  *os.File
	lastSeq uint64
	bytes   int64 // sum of the segments' sizes
	st      state
	notify  chan struct{}
	cursor  readCursor
	closed  bool

	// saved is when the state was last written, and dirty whether an
	// acknowledgement since then is still only in memory.
	saved time.Time
	dirty bool

	// wbuf is reused for every append's encoded frames.
	wbuf []byte

	// The read side: one open segment, its limited view, and the frame
	// reader whose buffers are reused for every read.
	rf    *os.File
	rfSeg *segment
	lr    io.LimitedReader
	rd    *frameReader

	// oldest caches where the oldest waiting record is, so Stats need not
	// read the disk while acknowledgements have not moved past it.
	oldest oldestCache
}

// readCursor remembers where the last sequential read stopped, so a reader
// walking forward does not rescan a segment from its start on every call.
type readCursor struct {
	seg *segment
	off int64
	seq uint64
}

// oldestCache is the first record after an acknowledgement: in which
// segment, at which offset, with which sequence number and time.
type oldestCache struct {
	seg *segment
	off int64
	seq uint64
	at  int64
}

// Open opens or creates the spool in dir.
func Open(dir string, opt Options) (*Spool, error) {
	if opt.MaxBytes <= 0 {
		opt.MaxBytes = 1 << 30
	}
	if opt.SegmentBytes <= 0 {
		opt.SegmentBytes = 16 << 20
	}
	if opt.SyncEvery <= 0 {
		opt.SyncEvery = time.Second
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	st, err := loadState(dir)
	if err != nil {
		return nil, fmt.Errorf("spool: read state: %w", err)
	}
	segs, err := listSegments(dir)
	if err != nil {
		return nil, err
	}
	s := &Spool{dir: dir, opt: opt, st: st, notify: make(chan struct{}, 1)}
	s.rd = newFrameReader(&s.lr)
	if err := s.recover(segs); err != nil {
		return nil, err
	}
	return s, nil
}

// recover scans the segments found on disk, dropping a torn tail and empty
// leftovers, and works out the last sequence number.
func (s *Spool) recover(segs []*segment) error {
	for _, seg := range segs {
		if err := seg.scan(); err != nil {
			return fmt.Errorf("spool: scan %s: %w", seg.path, err)
		}
	}
	lost := s.countCutShort(segs)
	for i, seg := range segs {
		if seg.count == 0 && i < len(segs)-1 {
			if err := os.Remove(seg.path); err != nil {
				return err
			}
			continue
		}
		s.segs = append(s.segs, seg)
		s.bytes += seg.size
		if seg.count > 0 {
			s.lastSeq = seg.last
		}
	}
	// Sequence numbers never repeat, even when every segment has been
	// acknowledged and deleted.
	s.lastSeq = max(s.lastSeq, s.st.Acked)
	if len(s.segs) > 0 && s.segs[0].count > 0 && s.st.Acked+1 < s.segs[0].first {
		s.st.Acked = s.segs[0].first - 1
	}
	// A crash between saving an acknowledgement and deleting the segments it
	// covered leaves them behind; finish the job.
	for len(s.segs) > 1 && s.segs[0].last <= s.st.Acked {
		if err := s.removeOldest(); err != nil {
			return err
		}
	}
	if lost > 0 {
		s.st.Dropped += lost
		return s.save()
	}
	return nil
}

// countCutShort counts the records lost from segments that scan cut short.
// A segment that is not the last ends just before the next one begins, so a
// gap there is records that were written, synced and then damaged: a torn
// tail can only be in the last segment, whose records were never confirmed.
func (s *Spool) countCutShort(segs []*segment) uint64 {
	var lost uint64
	for i := 0; i+1 < len(segs); i++ {
		seg, want := segs[i], segs[i+1].first-1
		have := seg.first - 1
		if seg.count > 0 {
			have = seg.last
		}
		if from := max(have, s.st.Acked); want > from {
			lost += want - from
		}
	}
	return lost
}

// Notify returns a channel that receives after records are appended.
func (s *Spool) Notify() <-chan struct{} { return s.notify }

// Append writes recs durably, assigning their sequence numbers in place, and
// returns recs. Nothing is returned until the write is synced.
func (s *Spool) Append(recs []Record) ([]Record, error) {
	if len(recs) == 0 {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("spool: closed")
	}
	if err := s.ensureActive(); err != nil {
		return nil, err
	}
	buf := s.wbuf[:0]
	for i := range recs {
		recs[i].Seq = s.lastSeq + uint64(i) + 1
		var err error
		if buf, err = appendFrame(buf, &recs[i]); err != nil {
			return nil, err
		}
	}
	// A burst of large records must not pin a large buffer for good.
	if cap(buf) <= 4<<20 {
		s.wbuf = buf
	}
	if err := s.write(buf); err != nil {
		return nil, err
	}
	seg := s.segs[len(s.segs)-1]
	seg.count += uint64(len(recs))
	seg.last = recs[len(recs)-1].Seq
	seg.size += int64(len(buf))
	s.bytes += int64(len(buf))
	s.lastSeq = seg.last
	if err := s.enforceCap(); err != nil {
		return recs, err
	}
	select {
	case s.notify <- struct{}{}:
	default:
	}
	return recs, nil
}

func (s *Spool) write(buf []byte) error {
	if _, err := s.active.Write(buf); err != nil {
		return fmt.Errorf("spool: write: %w", err)
	}
	if err := s.active.Sync(); err != nil {
		return fmt.Errorf("spool: sync: %w", err)
	}
	return nil
}

// ensureActive opens the segment to append to, starting a new one when there
// is none or the current one is full.
func (s *Spool) ensureActive() error {
	if n := len(s.segs); n > 0 && s.segs[n-1].size < s.opt.SegmentBytes && !s.segs[n-1].broken {
		if s.active != nil {
			return nil
		}
		f, err := os.OpenFile(s.segs[n-1].path, os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		s.active = f
		return nil
	}
	if s.active != nil {
		if err := s.active.Close(); err != nil {
			return err
		}
		s.active = nil
	}
	seg := &segment{path: segmentPath(s.dir, s.lastSeq+1), first: s.lastSeq + 1}
	f, err := os.OpenFile(seg.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if err := syncDir(s.dir); err != nil {
		_ = f.Close()
		return err
	}
	s.active = f
	s.segs = append(s.segs, seg)
	return nil
}

// enforceCap deletes the oldest segments while the spool is over MaxBytes,
// counting any unacknowledged records in them as dropped. The active segment
// is never deleted.
func (s *Spool) enforceCap() error {
	if len(s.segs) <= 1 || s.bytes <= s.opt.MaxBytes {
		return nil
	}
	for len(s.segs) > 1 && s.bytes > s.opt.MaxBytes {
		seg := s.segs[0]
		if seg.count > 0 && seg.last > s.st.Acked {
			s.st.Dropped += seg.last - max(s.st.Acked, seg.first-1)
			s.st.Acked = seg.last
		}
		// Saved before the delete: the dropped count, and an
		// acknowledgement that the segment no longer backs, must not be lost.
		if err := s.save(); err != nil {
			return err
		}
		if err := s.removeOldest(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Spool) removeOldest() error {
	seg := s.segs[0]
	if s.rfSeg == seg {
		// Windows cannot delete a file that is open.
		s.closeReader()
	}
	if err := os.Remove(seg.path); err != nil {
		return err
	}
	if s.cursor.seg == seg {
		s.cursor = readCursor{}
	}
	if s.oldest.seg == seg {
		s.oldest = oldestCache{}
	}
	s.bytes -= seg.size
	s.segs[0] = nil
	s.segs = s.segs[1:]
	return nil
}

// save writes the state now.
func (s *Spool) save() error {
	if err := saveState(s.dir, s.st); err != nil {
		return err
	}
	s.saved = time.Now()
	s.dirty = false
	return nil
}

// Ack records that every record up to and including upTo was delivered, and
// deletes the segments that hold only delivered records.
func (s *Spool) Ack(upTo uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if upTo > s.lastSeq {
		return fmt.Errorf("spool: ack %d beyond last sequence %d", upTo, s.lastSeq)
	}
	if upTo <= s.st.Acked {
		return nil
	}
	s.st.Acked = upTo
	deletes := len(s.segs) > 1 && s.segs[0].last <= s.st.Acked
	if !deletes && time.Since(s.saved) < s.opt.SyncEvery {
		s.dirty = true
		return nil
	}
	// The acknowledgement is saved before the segments it covers are
	// deleted, so a crash between the two cannot reuse their numbers.
	if err := s.save(); err != nil {
		return err
	}
	for len(s.segs) > 1 && s.segs[0].last <= s.st.Acked {
		if err := s.removeOldest(); err != nil {
			return err
		}
	}
	return nil
}

// Flush saves an acknowledgement still held only in memory.
func (s *Spool) Flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirty {
		return nil
	}
	return s.save()
}

// ReadFrom returns up to limit records with a sequence number above after,
// in order. Their Raw slices may share memory with each other, but never
// overlap, and later reads never change them.
func (s *Spool) ReadFrom(after uint64, limit int) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || after >= s.lastSeq {
		return nil, nil
	}
	return s.readFrom(make([]Record, 0, min(uint64(limit), s.lastSeq-after)), after, limit)
}

// ReadInto is ReadFrom for a caller that is done with the records before it
// reads again, as the uplink is once a batch is sent: it appends to dst[:0],
// and the records' Raw, DeviceID and Port stay valid only until the next
// ReadInto. In return a steady stream of batches allocates nothing.
func (s *Spool) ReadInto(dst []Record, after uint64, limit int) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(dst)
	if limit <= 0 || after >= s.lastSeq {
		return dst[:0], nil
	}
	s.rd.rslab = s.rd.rslab[:0]
	s.rd.reuse = true
	out, err := s.readFrom(dst[:0], after, limit)
	s.rd.reuse = false
	// A batch of large records must not pin a large buffer for good.
	if cap(s.rd.rslab) > 4<<20 {
		s.rd.rslab = nil
	}
	return out, err
}

func (s *Spool) readFrom(out []Record, after uint64, limit int) ([]Record, error) {
	if s.closed {
		return out, errors.New("spool: closed")
	}
	for _, seg := range s.segs {
		if seg.count == 0 || seg.last <= after || len(out) >= limit {
			continue
		}
		from := int64(0)
		if s.cursor.seg == seg && s.cursor.seq <= after && len(out) == 0 {
			from = s.cursor.off
		}
		had := len(out)
		var off int64
		var err error
		if out, off, err = s.readSeg(seg, after, from, limit, out); err != nil {
			return out, err
		}
		if n := len(out); n > had {
			s.cursor = readCursor{seg: seg, off: off, seq: out[n-1].Seq}
		}
	}
	return out, nil
}

// readSeg appends to out the records in seg with a sequence number above
// after, starting at byte offset from, until out holds limit. It returns the
// offset just past the last record read.
func (s *Spool) readSeg(seg *segment, after uint64, from int64, limit int, out []Record) ([]Record, int64, error) {
	if err := s.openAt(seg, from); err != nil {
		return out, from, err
	}
	off := from
	good := seg.first - 1 // the last record read whole
	if from > 0 && s.cursor.seg == seg {
		good = s.cursor.seq
	}
	for len(out) < limit {
		rec, n, err := s.rd.next(true)
		if errors.Is(err, io.EOF) {
			break
		}
		if errors.Is(err, errBadFrame) {
			return out, off, s.breakSegment(seg, off, good)
		}
		if err != nil {
			return out, off, fmt.Errorf("spool: read %s at %d: %w", filepath.Base(seg.path), off, err)
		}
		off += n
		good = rec.Seq
		if rec.Seq > after {
			out = append(out, rec)
		}
	}
	return out, off, nil
}

// breakSegment gives up on what follows a corrupt frame at off in seg: the
// records after good there are counted as dropped, reads stop at off, and
// when seg is the one being appended to, the next append starts a new one.
// Without this one bad frame stopped every record after it from being sent.
func (s *Spool) breakSegment(seg *segment, off int64, good uint64) error {
	seg.broken, seg.readEnd = true, off
	if from := max(good, s.st.Acked); seg.count > 0 && seg.last > from {
		s.st.Dropped += seg.last - from
	}
	if s.segs[len(s.segs)-1] == seg && s.active != nil {
		_ = s.active.Close()
		s.active = nil
	}
	return s.save()
}

// openAt positions the spool's reader at offset from in seg, keeping the file
// open across reads of the same segment.
func (s *Spool) openAt(seg *segment, from int64) error {
	if s.rfSeg != seg {
		s.closeReader()
		f, err := os.Open(seg.path) //nolint:gosec // G304: a segment the spool itself created
		if err != nil {
			return err
		}
		s.rf, s.rfSeg = f, seg
	}
	if _, err := s.rf.Seek(from, io.SeekStart); err != nil {
		s.closeReader()
		return err
	}
	s.lr = io.LimitedReader{R: s.rf, N: max(seg.readable()-from, 0)}
	s.rd.r.Reset(&s.lr)
	return nil
}

func (s *Spool) closeReader() {
	if s.rf != nil {
		_ = s.rf.Close()
	}
	s.rf, s.rfSeg = nil, nil
}

// Stats reports what the spool holds. It reads the disk only when
// acknowledgements have moved past the oldest record it last found, and then
// only forward from there.
func (s *Spool) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Stats{
		LastSeq:  s.lastSeq,
		AckedSeq: s.st.Acked,
		Waiting:  s.lastSeq - s.st.Acked,
		Bytes:    s.bytes,
		Dropped:  s.st.Dropped,
	}
	if st.Waiting > 0 && !s.closed {
		st.OldestUnixNano = s.oldestAt()
	}
	return st
}

// Seqs reports the last sequence number written and the last acknowledged:
// what the uplink needs before each batch, without the rest of Stats.
func (s *Spool) Seqs() (last, acked uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastSeq, s.st.Acked
}

// oldestAt is the received time of the first record after the
// acknowledgement, or 0 when it cannot be read.
func (s *Spool) oldestAt() int64 {
	acked := s.st.Acked
	if s.oldest.seg != nil && s.oldest.seq > acked {
		return s.oldest.at
	}
	for _, seg := range s.segs {
		if seg.count == 0 || seg.last <= acked {
			continue
		}
		from := int64(0)
		if s.oldest.seg == seg {
			from = s.oldest.off
		}
		if err := s.openAt(seg, from); err != nil {
			return 0
		}
		if at, ok := s.findOldest(seg, from, acked); ok {
			return at
		}
	}
	return 0
}

// findOldest reads seg from offset from for the first record after acked. It
// reports false when the segment's readable part has none.
func (s *Spool) findOldest(seg *segment, from int64, acked uint64) (int64, bool) {
	off := from
	for {
		rec, n, err := s.rd.next(false)
		if err != nil {
			return 0, false
		}
		if rec.Seq > acked {
			s.oldest = oldestCache{seg: seg, off: off, seq: rec.Seq, at: rec.ReceivedAt}
			return rec.ReceivedAt, true
		}
		off += n
	}
}

// Close saves a pending acknowledgement and closes the files. The spool
// cannot be used after.
func (s *Spool) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	s.closeReader()
	var err error
	if s.dirty {
		err = s.save()
	}
	if s.active != nil {
		err = errors.Join(err, s.active.Close())
		s.active = nil
	}
	return err
}
