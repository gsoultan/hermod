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

import "net/netip"

// maxNames bounds the names kept for one clock: a clock's user capacity is in
// the thousands, and an upload cannot grow memory past this.
const maxNames = 100_000

// clock is what the receiver knows about one serial number: the sources
// reading it, each with the addresses it accepts the clock from, and the
// names its user uploads carried.
type clock struct {
	sources map[*Source][]netip.Prefix
	names   map[string]string
}

// allows reports whether any source reading the clock accepts addr. A source
// with no list accepts any address.
func (c *clock) allows(addr netip.Addr) bool {
	for _, nets := range c.sources {
		if len(nets) == 0 {
			return true
		}
		for _, n := range nets {
			if addr.IsValid() && n.Contains(addr.Unmap()) {
				return true
			}
		}
	}
	return false
}

func (c *clock) learn(users map[string]string) {
	for pin, name := range users {
		if _, known := c.names[pin]; !known && len(c.names) >= maxNames {
			continue
		}
		c.names[pin] = name
	}
}
