// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package zkteco reads ZKTeco time attendance clocks over their standalone
// protocol, the one the ZKTeco SDK uses on port 4370: TCP for current
// firmware, UDP for older ZEM100 and ZEM200 models. It is read-only by
// design: it reads device information, the attendance log and, when asked,
// the user list, and it can register for live punches. It never requests
// fingerprint, face or palm templates, never keeps user passwords, and never
// clears or changes anything on the device.
//
// The protocol is request and reply. Each packet is an 8-byte header
// (command, checksum, session id, reply id, each 16-bit little endian) and
// data; over TCP every packet is preceded by the magic 50 50 82 7D and a
// 32-bit length.
package zkteco

import (
	"encoding/binary"
	"errors"
)

// Commands and replies used here. Names follow the ZKTeco SDK.
const (
	cmdUserTempRead  = 9    // read a table such as users (with fctUser)
	cmdOptionsRead   = 11   // read an option, "~SerialNumber" and so on
	cmdAttLogRead    = 13   // read the attendance log
	cmdGetFreeSizes  = 50   // counts and capacities
	cmdGetTime       = 201  // the device clock
	cmdRegEvent      = 500  // register for live events; also the event itself
	cmdConnect       = 1000 // open a session
	cmdExit          = 1001 // close it
	cmdGetVersion    = 1100 // firmware version
	cmdAuth          = 1102 // answer the Comm key challenge
	cmdPrepareData   = 1500 // a data transfer of the given size follows
	cmdData          = 1501 // data
	cmdFreeData      = 1502 // release the device's read buffer
	cmdPrepareBuffer = 1503 // fill the read buffer with a table
	cmdReadBuffer    = 1504 // read part of the read buffer

	replyOK     = 2000
	replyError  = 2001
	replyUnauth = 2005

	fctUser = 5 // the user table, for cmdUserTempRead

	eventAttLog = 1 // live event flag: a punch
)

const headerSize = 8

// replyIDWrap is where the reply id wraps: the SDK counts modulo 65535.
const replyIDWrap = 65535

// packet is one protocol packet without its TCP framing.
type packet struct {
	command uint16
	session uint16
	reply   uint16
	data    []byte
}

// encodePacket builds a packet with its checksum.
func encodePacket(command, session, reply uint16, data []byte) []byte {
	b := make([]byte, headerSize+len(data))
	binary.LittleEndian.PutUint16(b[0:], command)
	binary.LittleEndian.PutUint16(b[4:], session)
	binary.LittleEndian.PutUint16(b[6:], reply)
	copy(b[headerSize:], data)
	binary.LittleEndian.PutUint16(b[2:], checksum(b))
	return b
}

// decodePacket splits a packet into its header fields and data. The
// checksum is not checked: TCP and UDP already check the bytes, and devices
// and client libraries disagree on its last step.
func decodePacket(b []byte) (packet, error) {
	if len(b) < headerSize {
		return packet{}, errors.New("zkteco: packet shorter than its header")
	}
	return packet{
		command: binary.LittleEndian.Uint16(b[0:]),
		session: binary.LittleEndian.Uint16(b[4:]),
		reply:   binary.LittleEndian.Uint16(b[6:]),
		data:    b[headerSize:],
	}, nil
}

// checksum is the 16-bit one's complement of the one's complement sum of b's
// little-endian words. encodePacket calls it while the checksum field is still
// zero.
func checksum(b []byte) uint16 {
	var sum uint32
	for i := 0; i+1 < len(b); i += 2 {
		sum += uint32(binary.LittleEndian.Uint16(b[i:]))
		sum = sum&0xffff + sum>>16
	}
	if len(b)%2 == 1 {
		sum += uint32(b[len(b)-1])
		sum = sum&0xffff + sum>>16
	}
	return ^uint16(sum)
}
