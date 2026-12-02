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

// User is one user on the device, without the password the device also
// stores: it is dropped while parsing and never kept.
type User struct {
	UID       int
	UserID    string
	Name      string
	Privilege int // 0 user, 2 enroller, 6 manager, 14 administrator
	Card      uint32
	Group     string
}
