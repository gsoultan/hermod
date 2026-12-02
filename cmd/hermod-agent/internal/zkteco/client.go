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
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
)

// ErrCommKey is a device that refused the Comm key, or asked for one when
// none was set.
var ErrCommKey = errors.New("zkteco: the device refused the Comm key")

// ErrClosed is a request on a closed client.
var ErrClosed = errors.New("zkteco: client closed")

// maxTable bounds a table read: 100,000 punches of 40 bytes is 4 MB, so a
// size far above it is a corrupt answer.
const maxTable = 64 << 20

// Client is one session with a device. Its methods may be called from
// several goroutines; requests take turns on the connection.
type Client struct {
	opt Options

	mu      sync.Mutex
	w       wire
	session uint16
	reply   uint16
	closed  bool
	broken  error
	pending []Punch // live punches that arrived during a request
}

// Dial connects to the device at addr (host:port), opens a session and
// answers the Comm key challenge when the device asks.
func Dial(ctx context.Context, addr string, opt Options) (*Client, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, opt.network(), addr)
	if err != nil {
		return nil, err
	}
	var w wire = tcpWire{conn}
	if opt.network() != "tcp" {
		w = udpWire{conn}
	}
	c := &Client{opt: opt, w: w, reply: replyIDWrap - 1}
	if err := c.connect(ctx); err != nil {
		_ = w.close()
		return nil, err
	}
	return c, nil
}

func (c *Client) connect(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, err := c.exchange(ctx, cmdConnect, nil)
	if err != nil {
		return err
	}
	c.session = p.session
	if p.command == replyUnauth {
		if p, err = c.exchange(ctx, cmdAuth, commKey(c.opt.CommKey, c.session)); err != nil {
			return err
		}
	}
	switch p.command {
	case replyOK:
		return nil
	case replyUnauth:
		return ErrCommKey
	default:
		return fmt.Errorf("zkteco: the device refused the connection (reply %d)", p.command)
	}
}

// Close ends the session and the connection. It may be called more than
// once.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	if c.broken == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_, _ = c.exchange(ctx, cmdExit, nil)
		cancel()
	}
	err := c.w.close()
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

// Info reads the serial number, model, platform and firmware version. Only
// the serial number is required; firmware that does not know an option
// leaves it empty.
func (c *Client) Info(ctx context.Context) (Info, error) {
	serial, err := c.option(ctx, "~SerialNumber")
	if err != nil {
		return Info{}, err
	}
	info := Info{SerialNumber: serial}
	info.Model, _ = c.option(ctx, "~DeviceName")
	info.Platform, _ = c.option(ctx, "~Platform")
	if p, err := c.request(ctx, cmdGetVersion, nil); err == nil && p.command == replyOK {
		info.Firmware = cutNUL(p.data)
	}
	return info, ctx.Err()
}

func (c *Client) option(ctx context.Context, name string) (string, error) {
	p, err := c.request(ctx, cmdOptionsRead, append([]byte(name), 0))
	if err != nil {
		return "", err
	}
	if p.command != replyOK {
		return "", fmt.Errorf("zkteco: the device does not report %s", name)
	}
	_, v, _ := bytes.Cut([]byte(cutNUL(p.data)), []byte("="))
	return string(v), nil
}

func cutNUL(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(bytes.TrimSpace(b))
}

// Sizes reads the device's counts and capacities.
func (c *Client) Sizes(ctx context.Context) (Sizes, error) {
	p, err := c.request(ctx, cmdGetFreeSizes, nil)
	if err != nil {
		return Sizes{}, err
	}
	if p.command != replyOK || len(p.data) < 80 {
		return Sizes{}, fmt.Errorf("zkteco: the device did not report its sizes (reply %d)", p.command)
	}
	f := func(i int) int { return int(int32(binary.LittleEndian.Uint32(p.data[i*4:]))) }
	s := Sizes{Users: f(4), Fingerprints: f(6), Punches: f(8), Cards: f(12),
		UserCapacity: f(15), PunchCapacity: f(16)}
	if len(p.data) >= 92 {
		s.Faces = int(int32(binary.LittleEndian.Uint32(p.data[80:])))
	}
	return s, nil
}

// Clock reads the device's wall clock, in UTC as a carrier.
func (c *Client) Clock(ctx context.Context) (time.Time, error) {
	p, err := c.request(ctx, cmdGetTime, nil)
	if err != nil {
		return time.Time{}, err
	}
	if p.command != replyOK || len(p.data) < 4 {
		return time.Time{}, fmt.Errorf("zkteco: the device did not report its clock (reply %d)", p.command)
	}
	return decodeTime(binary.LittleEndian.Uint32(p.data)), nil
}

// Punches reads the whole attendance log, oldest first. Records that hold
// only the internal uid come back without a UserID.
func (c *Client) Punches(ctx context.Context) ([]Punch, error) {
	s, err := c.Sizes(ctx)
	if err != nil || s.Punches == 0 {
		return nil, err
	}
	data, err := c.readTable(ctx, cmdAttLogRead, 0)
	if err != nil {
		return nil, err
	}
	return parsePunches(data, s.Punches)
}

// Users reads the user list, without passwords.
func (c *Client) Users(ctx context.Context) ([]User, error) {
	s, err := c.Sizes(ctx)
	if err != nil || s.Users == 0 {
		return nil, err
	}
	data, err := c.readTable(ctx, cmdUserTempRead, fctUser)
	if err != nil {
		return nil, err
	}
	return parseUsers(data, s.Users)
}

// Listen asks the device to send each punch as it happens. Next returns
// them.
func (c *Client) Listen(ctx context.Context) error {
	p, err := c.request(ctx, cmdRegEvent, binary.LittleEndian.AppendUint32(nil, eventAttLog))
	if err != nil {
		return err
	}
	if p.command != replyOK {
		return fmt.Errorf("zkteco: the device refused live events (reply %d)", p.command)
	}
	return nil
}

// Next waits for live punches until ctx ends, and returns ctx's error when it
// does. Punches that arrived during another request come first.
func (c *Client) Next(ctx context.Context) ([]Punch, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.usable(); err != nil {
		return nil, err
	}
	for {
		if len(c.pending) > 0 {
			out := c.pending
			c.pending = nil
			return out, nil
		}
		raw, err := c.recv(ctx, time.Time{})
		if err != nil {
			return nil, err
		}
		if p, err := decodePacket(raw); err == nil && p.command == cmdRegEvent {
			c.takeEvent(p)
		}
	}
}

// request sends one command and returns its reply.
func (c *Client) request(ctx context.Context, cmd uint16, data []byte) (packet, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.usable(); err != nil {
		return packet{}, err
	}
	return c.exchange(ctx, cmd, data)
}

func (c *Client) usable() error {
	if c.closed {
		return ErrClosed
	}
	return c.broken
}

// exchange sends cmd and returns the next packet that is not a live event.
// The caller holds mu.
func (c *Client) exchange(ctx context.Context, cmd uint16, data []byte) (packet, error) {
	c.reply = (c.reply + 1) % replyIDWrap
	if err := c.w.send(encodePacket(cmd, c.session, c.reply, data)); err != nil {
		c.broken = err
		return packet{}, err
	}
	return c.receive(ctx)
}

// receive returns the next packet that is not a live event, within the
// request timeout.
func (c *Client) receive(ctx context.Context) (packet, error) {
	deadline := time.Now().Add(c.opt.timeout())
	for {
		raw, err := c.recv(ctx, deadline)
		if err != nil {
			return packet{}, err
		}
		p, err := decodePacket(raw)
		if err != nil {
			c.broken = err
			return packet{}, err
		}
		if p.command == cmdRegEvent {
			c.takeEvent(p)
			continue
		}
		c.reply = p.reply
		return p, nil
	}
}

// recv waits for one packet until deadline (none when zero) or ctx ends.
// A wait that ends between packets leaves the connection usable; any other
// failure marks it broken.
func (c *Client) recv(ctx context.Context, deadline time.Time) ([]byte, error) {
	fromCtx := false
	if d, ok := ctx.Deadline(); ok && (deadline.IsZero() || !d.After(deadline)) {
		deadline, fromCtx = d, true
	}
	_ = c.w.setDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = c.w.setDeadline(time.Unix(1, 0)) })
	raw, err := c.w.recv()
	stop()
	switch {
	case err == nil:
		return raw, nil
	case errors.Is(err, errTimeout) && ctx.Err() != nil:
		return nil, ctx.Err()
	case errors.Is(err, errTimeout) && fromCtx:
		// The socket deadline can fire a moment before ctx's own timer.
		return nil, context.DeadlineExceeded
	case errors.Is(err, errTimeout):
		return nil, fmt.Errorf("zkteco: the device did not answer within %v", c.opt.timeout())
	default:
		c.broken = err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
}

// takeEvent keeps a live event's punches and acknowledges it, as firmware
// waits for before it sends the next.
func (c *Client) takeEvent(p packet) {
	c.pending = append(c.pending, parseEvent(p.data)...)
	if err := c.w.send(encodePacket(replyOK, c.session, 0, nil)); err != nil {
		c.broken = err
	}
}

// readTable reads a table through the device's read buffer: prepare it,
// read it in chunks, free it.
func (c *Client) readTable(ctx context.Context, table uint16, fct uint32) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.usable(); err != nil {
		return nil, err
	}
	req := []byte{1}
	req = binary.LittleEndian.AppendUint16(req, table)
	req = binary.LittleEndian.AppendUint32(req, fct)
	req = binary.LittleEndian.AppendUint32(req, 0)
	p, err := c.exchange(ctx, cmdPrepareBuffer, req)
	if err != nil {
		return nil, err
	}
	switch {
	case p.command == cmdData:
		return bytes.Clone(p.data), nil // small enough to come at once
	case p.command != replyOK || len(p.data) < 5:
		return nil, fmt.Errorf("zkteco: the device refused to read table %d (reply %d)", table, p.command)
	}
	size := int(binary.LittleEndian.Uint32(p.data[1:]))
	if size > maxTable {
		return nil, fmt.Errorf("zkteco: the device announced a %d-byte table", size)
	}
	out := make([]byte, 0, size)
	for len(out) < size {
		chunk, err := c.readChunk(ctx, len(out), min(c.w.chunk(), size-len(out)))
		if err != nil {
			return nil, err
		}
		out = append(out, chunk...)
	}
	if _, err := c.exchange(ctx, cmdFreeData, nil); err != nil {
		return nil, err
	}
	return out, nil
}

// readChunk reads size bytes from start of the read buffer. The device sends
// them in one DATA packet, or announces them with PREPARE_DATA and sends
// DATA packets until ACK_OK.
func (c *Client) readChunk(ctx context.Context, start, size int) ([]byte, error) {
	req := binary.LittleEndian.AppendUint32(nil, uint32(start))
	req = binary.LittleEndian.AppendUint32(req, uint32(size))
	p, err := c.exchange(ctx, cmdReadBuffer, req)
	if err != nil {
		return nil, err
	}
	switch p.command {
	case cmdData:
		return chunkOf(p.data, size)
	case cmdPrepareData:
	default:
		return nil, fmt.Errorf("zkteco: the device refused a buffer read (reply %d)", p.command)
	}
	var out []byte
	for {
		p, err := c.receive(ctx)
		if err != nil {
			return nil, err
		}
		switch p.command {
		case cmdData:
			out = append(out, p.data...)
		case replyOK:
			return chunkOf(out, size)
		default:
			c.broken = fmt.Errorf("zkteco: reply %d in the middle of a data transfer", p.command)
			return nil, c.broken
		}
	}
}

func chunkOf(b []byte, size int) ([]byte, error) {
	if len(b) < size {
		return nil, fmt.Errorf("zkteco: the device sent %d of %d bytes", len(b), size)
	}
	return bytes.Clone(b[:size]), nil
}
