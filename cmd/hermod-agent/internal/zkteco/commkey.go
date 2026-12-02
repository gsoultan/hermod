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

import "encoding/binary"

// commTicks is the tick byte the SDK mixes into the Comm key answer.
const commTicks = 50

// commKey is the answer to a device's Comm key challenge for this session:
// the key's 32 bits reversed, plus the session id, XORed with "ZKSO", its
// 16-bit halves swapped, then XORed with the tick byte, which also takes the
// third place.
func commKey(key uint32, session uint16) []byte {
	var k uint32
	for i := range 32 {
		k <<= 1
		if key&(1<<i) != 0 {
			k |= 1
		}
	}
	k += uint32(session)
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], k)
	b[0] ^= 'Z'
	b[1] ^= 'K'
	b[2] ^= 'S'
	b[3] ^= 'O'
	b = [4]byte{b[2], b[3], b[0], b[1]}
	return []byte{b[0] ^ commTicks, b[1] ^ commTicks, commTicks, b[3] ^ commTicks}
}
