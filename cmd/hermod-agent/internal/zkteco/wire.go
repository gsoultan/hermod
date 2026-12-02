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
	"fmt"
	"io"
	"net"
	"os"
	"time"
)

// tcpMagic starts every packet on a TCP connection.
var tcpMagic = [4]byte{0x50, 0x50, 0x82, 0x7d}

// maxPacket bounds one packet a device may send: the largest buffer read is
// just under 64 KiB, so anything far above it is a corrupt length.
const maxPacket = 1 << 20

// errTimeout is a wait that ended before any byte of a packet arrived. The
// connection is still usable.
var errTimeout = errors.New("zkteco: no packet in time")

// wire moves whole packets over one connection.
type wire interface {
	send(p []byte) error
	// recv returns the next packet. errTimeout means nothing arrived and
	// the connection is intact; any other error leaves it unusable.
	recv() ([]byte, error)
	setDeadline(t time.Time) error
	close() error
	// chunk is the largest buffer read to ask for at once.
	chunk() int
}

type tcpWire struct{ c net.Conn }

func (w tcpWire) send(p []byte) error {
	b := make([]byte, 0, 8+len(p))
	b = append(b, tcpMagic[:]...)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(p)))
	_, err := w.c.Write(append(b, p...))
	return err
}

func (w tcpWire) recv() ([]byte, error) {
	var top [8]byte
	n, err := io.ReadFull(w.c, top[:])
	if n == 0 && errors.Is(err, os.ErrDeadlineExceeded) {
		return nil, errTimeout
	}
	if err != nil {
		return nil, err
	}
	if [4]byte(top[:4]) != tcpMagic {
		return nil, fmt.Errorf("zkteco: not a ZKTeco packet (starts %x)", top[:4])
	}
	size := binary.LittleEndian.Uint32(top[4:])
	if size < headerSize || size > maxPacket {
		return nil, fmt.Errorf("zkteco: packet length %d out of range", size)
	}
	b := make([]byte, size)
	if _, err := io.ReadFull(w.c, b); err != nil {
		return nil, err
	}
	return b, nil
}

func (w tcpWire) setDeadline(t time.Time) error { return w.c.SetDeadline(t) }
func (w tcpWire) close() error                  { return w.c.Close() }
func (w tcpWire) chunk() int                    { return 0xffc0 }

// udpWire is a connected UDP socket: one datagram is one packet.
type udpWire struct{ c net.Conn }

func (w udpWire) send(p []byte) error {
	_, err := w.c.Write(p)
	return err
}

func (w udpWire) recv() ([]byte, error) {
	b := make([]byte, 65536)
	n, err := w.c.Read(b)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return nil, errTimeout
	}
	if err != nil {
		return nil, err
	}
	return b[:n], nil
}

func (w udpWire) setDeadline(t time.Time) error { return w.c.SetDeadline(t) }
func (w udpWire) close() error                  { return w.c.Close() }
func (w udpWire) chunk() int                    { return 16 * 1024 }
