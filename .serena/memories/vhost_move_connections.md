# Moving a workflow to another vhost takes its connections along

Package `internal/workflow/vhostmove`; user doc `docs/vhost-move.md`.

Before 2026-12, `PUT /api/workflows/{id}` with a new `vhost` rewrote the workflow
row only. Sources and sinks carry their own `vhost`, so they stayed behind: not
listed on the new vhost's Connections page, blank in its editor (the editor loads
connections with `?vhost=`), counted "Not used" in the old one.

## Rules (Planner.Plan)

Connections a workflow names: source/sink node `RefID`, and a node's
`storage.NodeConfigSourceKeys` (`sourceId`, `sourceID`: db_lookup, Execute SQL,
ML train). Links followed: `batch_sql` `source_id`; `txgroup` `members`;
`failover` `primary_id` + `fallback_ids`. Users of a connection = workflows whose
closure (refs + links) contains it, in every vhost.

Only connections in the vhost being left are planned. Per connection:
UseExisting (same kind+type in the new vhost, configs equal after
`Registry.ResolveSecrets` in each side's own vhost; delete old if unused) →
Copy (used elsewhere) → Move (unused). Never copied/deduped: a source that is
position-bound (`State` non-empty, or a CDC-capable type with
`hermod.SourceUsesCDC`, which defaults to true) — moves if unused, else Keep;
linked groups — all Move if none shared, else all Keep. Sub-flow calls are
reported, never moved.

Problems (refuse the save): a moved/copied connection whose references do not
resolve in the new vhost; `Registry.CheckStepSecrets` on the workflow in the
new vhost (otherwise it would fail to start).

## Secrets (secrets.go, Planner.Vault)

With `Planner.Vault` set (a `storage.VHostSecretStore`), secrets read by the
moving parts (non-source/sink steps + Move/Copy item configs) are planned in
`Plan.Secrets`: copy (to lacks it; `RemoveOld` when nothing left in from reads
it), exists/differs (to has it; compared to from's value or the global one),
global (`ResolveSecrets` with vhost ""), missing (required ref, nowhere →
`missing_secret` problem). Without a Vault the legacy problems run. Readers in
from: workflows/sources/sinks not leaving (whole record JSON-scanned), ML models'
`TokenSecret`, and `ML_CALLBACK_SECRET` always. Apply copies (never overwrites a
secret `to` gained meanwhile: marks differs + Note); Undo deletes copies; Finish
removes `RemoveOld && !Kept` only after a fresh reader check (a failed check
keeps it). `?keep_secrets=A,B` on the PUT → `Plan.KeepOld`. A refusal answers
400 `{error, vhost_move}`. Values never leave the server.

## Order (Mover)

Apply (copy, move; undo on failure) → caller saves workflow (Undo on failure) →
Finish deletes replaced old connections only if, re-read, still unused; a failed
delete is a `Note`, not an error. Copies: name `<name> (<vhost>)` numbered if
taken (`sources.name`/`sinks.name` are UNIQUE across all vhosts), `State`,
`Status`, `WorkerID` cleared. Moves go through the Registry (`UpdateSource`/
`UpdateSink`) so its connection cache is dropped.

## API

- `POST /api/workflows/{id}/vhost-move` `{vhost, nodes}` → plan, writes nothing.
- `PUT /api/workflows/{id}` → response gains `vhost_move` (the carried-out plan).
  Decoding it into a struct that embeds `storage.Workflow` does not work: its
  `UnmarshalJSON` is promoted and swallows the other fields.
- `GET /api/connections/usage?vhost=` → per-connection `{total, other_vhosts}`
  for visible vhosts, plus `foreign`: other vhosts' connections this vhost's
  workflows use (name hidden when the caller cannot use that vhost).

## UI

`VHostMovePlan.tsx` under "Virtual host" in Flow settings, shown when the
vhost differs from the saved one (`savedVHostOf(persistedBaseline)`); the
drawer gets `workflowId` as a prop (no router hook, so tests render it bare).
Save notice: `moveSummary` (+ `secretOutcomes`). Secrets section:
`VHostMoveSecrets.tsx` (inline `saveVHostSecret` for a missing one, keep-a-copy
tick into `useVHostMoveStore.keep`, reset on vhost change and after a save). A
refused PUT (`saveExisting`, silent) fills `useVHostMoveStore.refused`, shown by
`MoveRefusedDialog` in `WorkflowModals`. `WorkflowEditorPage` reads a step's connection by id
when it is not in this vhost's lists. `ConnectionsList` uses the usage endpoint.

Promotion row: `VHostMovePromotion.tsx`, inside `VHostMovePlan`, UI-only (no
server plan field). Routes are per vhost (`linkForVHost`: own link, else the
legacy every-vhost link), so a move never carries one. It reads `/links` and
`/sent`: "Stops here" when the new vhost has no route (admin: Connect via
`viaForNewVHost` → `AddVHostsDialog preselect`), and "Already on X, in <old
target>" when a `deployed` promotion went through the old link and the new
route's target vhost differs — production matches by workflow id
(`admit`, receive.go) and refuses a send from a peer scoped to another vhost.
A warning only; the save is never blocked by it.

Tests: `vhostmove/*_test.go`, `workflow_vhost_move_test.go` (SQLite
reachability), `vhostmove/secrets_test.go`,
`ui/src/__tests__/vhostMovePlan.test.tsx`, `vhostMoveSecrets.test.tsx`, `vhostMovePromotion.test.tsx`, `connectionsList.test.tsx`.

Not covered: other paths that write a workflow (import, promote, rollback,
`ApplyWorkflowChange`) keep the vhost or have their own rules
(`workflow_import_vhost_test.go`); only the PUT moves connections.
