// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package storage

// rank places each role on the ladder Viewer < Operator < Editor <
// Administrator. Each role can do everything the roles below it can. A role
// that is not on the ladder ranks 0 and is allowed nothing.
func (r Role) rank() int {
	switch r {
	case RoleViewer:
		return 1
	case RoleOperator:
		return 2
	case RoleEditor:
		return 3
	case RoleAdministrator:
		return 4
	default:
		return 0
	}
}

// Valid reports whether r is one of the defined roles.
func (r Role) Valid() bool { return r.rank() > 0 }

// Allows reports whether a caller holding r may do what required may do.
func (r Role) Allows(required Role) bool {
	return r.Valid() && required.Valid() && r.rank() >= required.rank()
}

// CanEdit reports whether r may change workflows, connections and the other
// things an Editor changes.
func (r Role) CanEdit() bool { return r.Allows(RoleEditor) }

// CanOperate reports whether r may run workflows without changing them: turn
// one on or off, and replay a run or a dead letter, edited or not.
func (r Role) CanOperate() bool { return r.Allows(RoleOperator) }
