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
	"encoding/binary"
	"errors"
	"io"
	"net"
	"slices"
	"sync"
	"testing"
)

// fakeDevice is a ZKTeco clock in memory, speaking the protocol over TCP or
// UDP the way firmware does, so the client is tested against bytes on a
// socket rather than its own functions.
type fakeDevice struct {
	t       *testing.T
	commKey uint32 // nonzero: the device asks for it
	session uint16

	serial, name, platform, firmware string
	clock                            uint32
	punches                          []byte // the attendance table, with its total size first
	punchCount                       int
	users                            []byte
	userCount                        int
	// chunked makes the device answer a buffer read with PREPARE_DATA, the
	// data in packets of this size, then ACK_OK, as larger reads do.
	chunked int
	// small makes the device send a table straight back as one DATA packet.
	small bool

	mu       sync.Mutex
	commands []uint16
	events   chan []byte // live events to push once registered
	buffer   []byte
}

func newFakeDevice(t *testing.T) *fakeDevice {
	return &fakeDevice{t: t, session: 0x5a3c, serial: "CN8R2134500127", name: "SpeedFace-V5L",
		platform: "ZMM220_TFT", firmware: "Ver 6.60 Apr 2023", events: make(chan []byte, 8)}
}

func (d *fakeDevice) seen() []uint16 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.commands)
}

// serveTCP accepts one connection on a loopback port and returns its address.
func (d *fakeDevice) serveTCP() string {
	ln, err := (&net.ListenConfig{}).Listen(d.t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		d.t.Fatal(err)
	}
	d.t.Cleanup(func() { _ = ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		d.serve(tcpFrames{c}, c)
	}()
	return ln.Addr().String()
}

// serveUDP answers datagrams on a loopback port and returns its address.
func (d *fakeDevice) serveUDP() string {
	pc, err := (&net.ListenConfig{}).ListenPacket(d.t.Context(), "udp", "127.0.0.1:0")
	if err != nil {
		d.t.Fatal(err)
	}
	d.t.Cleanup(func() { _ = pc.Close() })
	go d.serve(&udpFrames{pc: pc}, nil)
	return pc.LocalAddr().String()
}

// frames is one side of the wire: whole packets in and out.
type frames interface {
	read() ([]byte, error)
	write([]byte) error
}

type tcpFrames struct{ c net.Conn }

func (f tcpFrames) read() ([]byte, error) {
	var top [8]byte
	if _, err := io.ReadFull(f.c, top[:]); err != nil {
		return nil, err
	}
	if !slices.Equal(top[:4], tcpMagic[:]) {
		return nil, errors.New("fake: bad magic")
	}
	b := make([]byte, binary.LittleEndian.Uint32(top[4:]))
	_, err := io.ReadFull(f.c, b)
	return b, err
}

func (f tcpFrames) write(p []byte) error {
	out := append(slices.Clone(tcpMagic[:]), binary.LittleEndian.AppendUint32(nil, uint32(len(p)))...)
	_, err := f.c.Write(append(out, p...))
	return err
}

type udpFrames struct {
	pc   net.PacketConn
	peer net.Addr
}

func (f *udpFrames) read() ([]byte, error) {
	b := make([]byte, 65536)
	n, addr, err := f.pc.ReadFrom(b)
	f.peer = addr
	return b[:n], err
}

func (f *udpFrames) write(p []byte) error {
	_, err := f.pc.WriteTo(p, f.peer)
	return err
}

func (d *fakeDevice) serve(f frames, closer io.Closer) {
	authed := d.commKey == 0
	registered := false
	in := make(chan []byte)
	go func() {
		defer close(in)
		for {
			b, err := f.read()
			if err != nil {
				return
			}
			in <- b
		}
	}()
	var reply uint16
	send := func(cmd uint16, data []byte) { _ = f.write(encodePacket(cmd, d.session, reply, data)) }
	for {
		var raw []byte
		var ok bool
		if registered {
			select {
			case raw, ok = <-in:
			case ev := <-d.events:
				_ = f.write(encodePacket(cmdRegEvent, d.session, 0, ev))
				continue
			}
		} else {
			raw, ok = <-in
		}
		if !ok {
			return
		}
		p, err := decodePacket(raw)
		if err != nil {
			d.t.Errorf("fake: %v", err)
			return
		}
		reply = p.reply
		d.mu.Lock()
		d.commands = append(d.commands, p.command)
		d.mu.Unlock()
		switch {
		case p.command == replyOK:
			continue // the client's acknowledgement of an event
		case p.command == cmdConnect:
			if authed {
				send(replyOK, nil)
			} else {
				send(replyUnauth, nil)
			}
		case p.command == cmdAuth:
			if slices.Equal(p.data, commKey(d.commKey, d.session)) {
				authed = true
				send(replyOK, nil)
			} else {
				send(replyUnauth, nil)
			}
		case !authed:
			send(replyUnauth, nil)
		case p.command == cmdExit:
			send(replyOK, nil)
			if closer != nil {
				_ = closer.Close()
			}
			return
		default:
			d.answer(p, send, &registered)
		}
	}
}

func (d *fakeDevice) answer(p packet, send func(uint16, []byte), registered *bool) {
	le := binary.LittleEndian
	switch p.command {
	case cmdOptionsRead:
		key := string(p.data[:len(p.data)-1])
		val := map[string]string{"~SerialNumber": d.serial, "~DeviceName": d.name, "~Platform": d.platform}[key]
		send(replyOK, []byte(key+"="+val+"\x00"))
	case cmdGetVersion:
		send(replyOK, []byte(d.firmware+"\x00"))
	case cmdGetTime:
		send(replyOK, le.AppendUint32(nil, d.clock))
	case cmdGetFreeSizes:
		f := make([]byte, 80+12)
		le.PutUint32(f[4*4:], uint32(d.userCount))
		le.PutUint32(f[8*4:], uint32(d.punchCount))
		le.PutUint32(f[15*4:], 3000)
		le.PutUint32(f[16*4:], 100000)
		send(replyOK, f)
	case cmdPrepareBuffer:
		table := le.Uint16(p.data[1:])
		fct := le.Uint32(p.data[3:])
		switch {
		case table == cmdAttLogRead:
			d.buffer = d.punches
		case table == cmdUserTempRead && fct == fctUser:
			d.buffer = d.users
		default:
			d.t.Errorf("fake: the client asked for table %d fct %d", table, fct)
			send(replyError, nil)
			return
		}
		if d.small {
			send(cmdData, d.buffer)
			return
		}
		send(replyOK, append([]byte{0}, le.AppendUint32(nil, uint32(len(d.buffer)))...))
	case cmdReadBuffer:
		start, size := int(le.Uint32(p.data)), int(le.Uint32(p.data[4:]))
		chunk := d.buffer[start : start+size]
		if d.chunked == 0 {
			send(cmdData, chunk)
			return
		}
		send(cmdPrepareData, le.AppendUint32(nil, uint32(len(chunk))))
		for len(chunk) > 0 {
			n := min(d.chunked, len(chunk))
			send(cmdData, chunk[:n])
			chunk = chunk[n:]
		}
		send(replyOK, nil)
	case cmdFreeData:
		d.buffer = nil
		send(replyOK, nil)
	case cmdRegEvent:
		*registered = le.Uint32(p.data) != 0
		send(replyOK, nil)
	default:
		d.t.Errorf("fake: unexpected command %d", p.command)
		send(replyError, nil)
	}
}
