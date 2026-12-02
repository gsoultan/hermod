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

import "time"

// The device keeps wall-clock time with no time zone. Times here are
// returned in UTC holding that wall clock; the caller applies the device's
// zone.

// decodeTime reads the 32-bit encoding of the attendance log: seconds since
// 2000-01-01 counted with 31-day months and 12-month years.
func decodeTime(n uint32) time.Time {
	sec := int(n % 60)
	n /= 60
	minute := int(n % 60)
	n /= 60
	hour := int(n % 24)
	n /= 24
	day := int(n%31) + 1
	n /= 31
	month := time.Month(n%12 + 1)
	year := int(n/12) + 2000
	return time.Date(year, month, day, hour, minute, sec, 0, time.UTC)
}

// encodeTime is the inverse of decodeTime, for years 2000 to 2099.
func encodeTime(t time.Time) uint32 {
	days := ((t.Year()%100)*12+int(t.Month())-1)*31 + t.Day() - 1
	return uint32(days*86400 + (t.Hour()*60+t.Minute())*60 + t.Second())
}

// decodeShortTime reads the six bytes of a live event: year since 2000,
// month, day, hour, minute, second. It refuses values out of range.
func decodeShortTime(b []byte) (time.Time, bool) {
	if len(b) < 6 {
		return time.Time{}, false
	}
	y, mo, d, h, mi, s := int(b[0]), int(b[1]), int(b[2]), int(b[3]), int(b[4]), int(b[5])
	if mo < 1 || mo > 12 || d < 1 || d > 31 || h > 23 || mi > 59 || s > 59 {
		return time.Time{}, false
	}
	return time.Date(2000+y, time.Month(mo), d, h, mi, s, 0, time.UTC), true
}
