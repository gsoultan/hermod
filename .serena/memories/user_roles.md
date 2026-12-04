# User roles

A ladder, each role doing everything the one below it does:
`Viewer` < `Operator` < `Editor` < `Administrator` (`storage.Role`, `internal/storage/role.go`).

- `Viewer`: reads.
- `Operator`: reads what a Viewer reads, and may run workflows without changing them
  (`role.CanOperate()`, routes guarded by `h.OperatorOnly`): turn them on and off
  (`POST /api/workflows/{id}/toggle`, `/batch/toggle`), replay a run
  (`POST /api/workflows/{id}/executions/{run_id}/replay`), replay dead letters, edited or not
  (`POST /api/dead-letters/{id}/replay`, `/{id}/check`, `/replay`), and replay every dead letter
  of one workflow (`POST /api/workflows/{id}/drain`). Not: edit, delete, export, rebuild, discard
  dead letters, run with typed input, connectors, secrets. Gets connector credentials redacted
  like a Viewer. The test simulation of a saved workflow is open to every role, so an Operator
  has it too.
- `Editor`: changes workflows, connections and the rest (`h.EditorOnly`).
- `Administrator`: everything (`h.AdminOnly`).

Rules:

- `RbacMiddleware` is `user.Role.Allows(required)`. A role not on the ladder (`""`, a typo such as
  `operator`) is allowed nothing. The old guard only refused `Viewer` on Editor routes, so any other
  string passed as an Editor.
- Ask what a role may do (`role.CanEdit()`, `role.CanOperate()`, `Allows`), never
  `role == RoleViewer` / `role != RoleViewer`: an equality check on Viewer hands an Operator
  every Editor right. Opening something to Viewers means `RbacMiddleware(storage.RoleViewer)` (or
  no guard), which Operators then inherit.
- Create and update user refuse an unknown role with 400; create defaults an empty role to Viewer
  (Administrator for the very first user).
- UI mirrors this in `ui/src/auth/roles.ts`: `canEditRole`, `canOperateFlows`, `ROLES`,
  `ROLE_SUMMARY` (the user form's role picker). Same rule: no `!== 'Viewer'` checks.

Tests: `internal/storage/role_test.go`, `internal/api/handlers/rbac_test.go`,
`internal/workflow/transport/http/operator_role_test.go`,
`internal/auth/transport/http/user_role_test.go`, `internal/api/handlers/operator_routes_test.go`,
`ui/src/__tests__/deadLettersPage.test.tsx`, `ui/src/__tests__/operatorRole.test.tsx`,
`ui/src/__tests__/flowViewShell.test.tsx`.
