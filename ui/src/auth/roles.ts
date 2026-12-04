/**
 * What each role may do in the UI. The server enforces the same rules
 * (storage.Role in internal/storage/role.go); these only keep buttons a
 * person cannot use off their screen.
 *
 * The roles form a ladder, each one doing everything the one below it does:
 * Viewer < Operator < Editor < Administrator. An Operator reads what a Viewer
 * reads and may also turn flows on and off, and nothing else.
 *
 * Ask "can this role edit?" rather than "is this a Viewer?": a check against
 * Viewer alone hands an Operator every Editor button.
 */
import type { Role } from '@/types'

export const ROLES: readonly Role[] = ['Administrator', 'Editor', 'Operator', 'Viewer']

/** One line per role, for the user form. */
export const ROLE_SUMMARY: Record<Role, string> = {
  Administrator: 'full access',
  Editor: 'build and change flows',
  Operator: 'turn flows on and off',
  Viewer: 'read only',
}

/** True for a role that may change flows, connections and the rest. */
export function canEditRole(role: string | null | undefined): boolean {
  return role === 'Administrator' || role === 'Editor'
}

/** True for a role that may turn a flow on or off. */
export function canToggleFlows(role: string | null | undefined): boolean {
  return canEditRole(role) || role === 'Operator'
}
