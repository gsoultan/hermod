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

import "testing"

// The roles form a ladder: each one can do everything the one below it can.
// Operator sits between Viewer and Editor. It reads what a Viewer reads and
// may also turn workflows on and off, and nothing it can do changes a
// workflow's definition, a connection or a user.
func TestRoleAllows(t *testing.T) {
	roles := []Role{RoleViewer, RoleOperator, RoleEditor, RoleAdministrator}
	for i, actor := range roles {
		for j, required := range roles {
			want := i >= j
			if got := actor.Allows(required); got != want {
				t.Errorf("%s.Allows(%s) = %v, want %v", actor, required, got, want)
			}
		}
	}
}

// A role nobody defined must not inherit anything. Before the ladder, the
// guard only refused a Viewer on an Editor route, so any other string, a typo
// such as "operator" included, passed it as though it were an Editor.
func TestUnknownRoleAllowsNothing(t *testing.T) {
	for _, actor := range []Role{"", "operator", "Superuser"} {
		for _, required := range []Role{RoleViewer, RoleOperator, RoleEditor, RoleAdministrator} {
			if actor.Allows(required) {
				t.Errorf("unknown role %q was allowed %s", actor, required)
			}
		}
		if actor.Valid() {
			t.Errorf("%q reported as a valid role", actor)
		}
	}
}

func TestRoleCapabilities(t *testing.T) {
	cases := []struct {
		role      Role
		canEdit   bool
		canToggle bool
	}{
		{RoleViewer, false, false},
		{RoleOperator, false, true},
		{RoleEditor, true, true},
		{RoleAdministrator, true, true},
	}
	for _, tc := range cases {
		if !tc.role.Valid() {
			t.Errorf("%s is not valid", tc.role)
		}
		if got := tc.role.CanEdit(); got != tc.canEdit {
			t.Errorf("%s.CanEdit() = %v, want %v", tc.role, got, tc.canEdit)
		}
		if got := tc.role.CanToggleWorkflows(); got != tc.canToggle {
			t.Errorf("%s.CanToggleWorkflows() = %v, want %v", tc.role, got, tc.canToggle)
		}
	}
}
