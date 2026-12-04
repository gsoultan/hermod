# User roles

A ladder, each role doing everything the one below it does:
`Viewer` < `Operator` < `Editor` < `Administrator` (`storage.Role`, `internal/storage/role.go`).

- `Viewer`: reads.
- `Operator`: reads what a Viewer reads, and may turn workflows on and off
  (`POST /api/workflows/{id}/toggle`, `POST /api/workflows/batch/toggle`, guarded by
  `h.OperatorOnly`). Nothing else: no edit, delete, export, drain, rebuild, test, connectors,
  secrets. Gets connector credentials redacted like a Viewer.
- `Editor`: changes workflows, connections and the rest (`h.EditorOnly`).
- `Administrator`: everything (`h.AdminOnly`).

Rules:

- `RbacMiddleware` is `user.Role.Allows(required)`. A role not on the ladder (`""`, a typo such as
  `operator`) is allowed nothing. The old guard only refused `Viewer` on Editor routes, so any other
  string passed as an Editor.
- Ask what a role may do (`role.CanEdit()`, `role.CanToggleWorkflows()`, `Allows`), never
  `role == RoleViewer` / `role != RoleViewer`: an equality check on Viewer hands an Operator
  every Editor right. Opening something to Viewers means `RbacMiddleware(storage.RoleViewer)` (or
  no guard), which Operators then inherit.
- Create and update user refuse an unknown role with 400; create defaults an empty role to Viewer
  (Administrator for the very first user).
- UI mirrors this in `ui/src/auth/roles.ts`: `canEditRole`, `canToggleFlows`, `ROLES`,
  `ROLE_SUMMARY` (the user form's role picker). Same rule: no `!== 'Viewer'` checks.

Tests: `internal/storage/role_test.go`, `internal/api/handlers/rbac_test.go`,
`internal/workflow/transport/http/operator_role_test.go`,
`internal/auth/transport/http/user_role_test.go`, `ui/src/__tests__/operatorRole.test.tsx`,
`ui/src/__tests__/flowViewShell.test.tsx`.
