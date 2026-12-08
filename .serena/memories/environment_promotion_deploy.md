### Environment promotion: what is checked when, and the image's config volume

**Promotion (internal/environment).** Staging previews against production
(`prepareWith` → `checkAgainst`), production checks again when it receives a
submission (`admit` → `hasConnections`, soak, vhost), and checks a third time
when an admin approves (`deploy` → `hasConnections` against the sending peer,
`sender()`). The third check exists because a promotion can wait hours for
approval: before it, a sink deleted on production after the release was sent
was deployed as a dangling `ref_id`. The promotion read "deployed" on both
sides while the worker failed every 10s with "sink node … refers to missing
sink". Now the promotion is `failed` with the missing ID in `reason`, and in a
release the members deployed before it are undone by `deployGroup`.

A peer revoked between send and approve is treated as limited to the
promotion's own vhost (never wider than the link was).

`admin_except_sender` compares usernames across instances
(`strings.EqualFold(p.Sender, username)`): an `admin` on staging cannot approve
as `admin` on production. Intended — it is the only cross-instance identity.

On the sender, `Promotion.FromEnv` holds the *destination's* name (see the
comment in promote.go); on the receiver it is the source's. The UI relies on it.

Verified end to end on two live instances (sqlite, `--mode=standalone`): pair,
match, release, approve, v2 onto a running workflow, Undo, unmatched-blocked,
connection-deleted-before-approve.

**One connection per server (connection.go).** A vhost added over an existing
connection gets its own Peer and token on the receiver, in the same `Group`
(the first peer's ID; `groupOf` falls back to the ID for older peers), so
scoping stays one token per vhost. `Peer.AddVHosts` (set from the pairing
code) decides whether it is issued at once or held as a `VHostRequest` for an
admin. On the sender the Link is `Pending` with no token and `Via` = the link
whose token asks again; `TestLink` → `askAgain`. A peer with `VHost == ""`
(every vhost, legacy) cannot add vhosts. The UI groups links by normalized URL
(`groupLinksByServer`) and peers by Group (`groupPeers`).

**Deciding from the sender (decide.go).** `Peer.Decide` (from the pairing
code's `AllowDeciding()` or `PATCH /peers/{id}`) lets the sender relay
approve/reject/rollback: `DecideSent` → `Remote.Decide` →
`POST /peer/decisions` → `PeerDecide`, which checks `p.PeerID == peer.ID`,
applies the rule to the relayed username (`approve(ctx, id, username, by, secretValues)`)
and records `name (via Instance)`. The sender learns it from the `decide`
feature in PeerInfo (`Link.Decide`, refreshed by TestLink; DecideSent
re-tests once when it is false). Remote 400/403/404/409 map back to the
same error kinds so the UI sees a 403/409, not a 502. A vhost added to a connection copies the
group peer's `Decide` (issueVHostPeer).

**Promote dialog (ui ReleaseDialog.tsx).** One screen; the fixes come from
structured preview fields `unmatched` (MatchRow without candidates: the
preview is Editor-visible, production's connections stay behind the
admin-only matching route, which the dialog calls for admins) and
`missing_envs` (`HERMOD_ENV_` + name, pkg/security/secrets/expand.go).
`problems()` skips the "Connections matched" check when `unmatched` covers
it. The flow page's header button is "Deploy" (`DeployButton`, aria "Deploy to
<link>"; `usePromoteTarget`: link for the vhost, else the legacy every-vhost
link; ready lane for how far behind). Its status is a tag on the button (new /
N behind / waiting / undone, none when up to date) and the whole sentence in its
tooltip (`deployStatus`); there is no separate strip box any more.

**A vhost that promotes nowhere (connect_request.go, UnlinkedFlow.tsx).** The
preview's `unlinked` rows carry `secrets` (`secretsUsed(wf, nil)`: what it
reads; which ones production lacks is only known once linked) and `asked`.
`UnlinkedFlow` replaces the old dead-end Alert: Administrator → **Connect X to
<server>** (`viaForNewVHost`: first server's non-pending vhost link, the token
`AddVHosts` asks with) opening `AddVHostsDialog preselect`; no server →
**Connect a server**; anyone else → **Ask an administrator** =
`POST /connect-requests` (EditorOnly; vhost taken from the workflow, never the
body; `MayUseVHost`; one per vhost, 409 when it already routes, cap 100).
`ConnectRequests()` filters out answered ones (vhost now has a link, via
`linkFor`) on read, and `RequestConnect` prunes them before writing. Admins see
them on Approvals (`ConnectRequests.tsx`, Connect / Dismiss = AdminOnly DELETE);
`waitingApprovals` adds `connectRequests` to `requests`. Note a pending link
counts as a route: the preview then errors "has not allowed vhost yet".

**Secret values UI (ui SecretValues.tsx).** One component for both sides
(`mode: 'send' | 'approve'`): up to `INLINE_SECRETS` (5) are inputs in place,
more open a window with search, an Empty filter fixed at open (rows do not
vanish while typing), `parseEnvBlock` paste, Clear all. `neededSecrets`
lists each name once with the flows using it; `filledValues` drops blanks,
so a blank never reaches the server. The approve card asks for
`secrets` minus `secrets_filled` and posts `{secrets}` only when something
was typed (API from PR #361). ReleaseDialog uses it in `send` mode over
`neededSecrets(all previews)`, sends `secrets` only when one was typed, and
the footer says "N secret values left for the approver".

**Container image config volume.** `/var/lib/hermod` must exist in the image
owned by 65532 *before* `VOLUME`, or Docker creates new named/anonymous volumes
root-owned and first-run setup fails with
`open /var/lib/hermod/db_config.yaml: permission denied` (plain `docker run`
and deploy/compose). Kubernetes was unaffected: the chart's `fsGroup` chowns the
PVC. CI's image smoke test now uses a named volume and runs
`POST /api/config/setup`; it used to set `HERMOD_CONFIG_DIR=/tmp/hermod`, which
hid the bug.

**Empty secret at approval (missing_secret_start_test.go).** `deploy` keeps a
workflow stopped (`applyPromoted(..., stopped)`, Active=false even if it was
running) when `deploySecrets` leaves `stillMissing` and the approver did not
pass `ApproveOptions.StartAnyway`; the promotion records `KeptStopped`.
Automatic (`none` rule) deploys never start anyway. The flag rides
`POST /promotions/{id}/approve` (`start_anyway`), `POST /sent/{id}/approve`
and `Decision.StartAnyway` for relayed approvals. `copyOutcome` copies the
deploy outcome (status, secrets, kept_stopped) into the sender's sent log.
UI: `StartChoice` and `startLine` in SecretValues.tsx, used by ReleaseCard
and SentReleases' WaitingRow.

Match connections dialog (Settings › Environments › server card › Match
connections, and step 3 of LinkWizard): `ConnectionMatching.tsx` is a RowList
of `.hermod-match-row` items (CSS in index.css; on a phone the picker drops to
a full-width second line). It has search (name, type, kind, target name) and a
FilterBar segment All / To check / Matched. Sort (missing, suggested, matched,
then name) and the filter use the server's saved status, never unsaved picks,
so a row does not jump or vanish while being edited. Tests:
`environments.test.tsx` "matching connections with a server".

**Secrets of sources and sinks.** The secrets a promotion needs are the
workflow's own `{{secret.NAME}}` (`references`) plus those the sources and
sinks it uses read in their Config (`configSecrets`). The receiver computes
them: `PeerCheck` adds the secrets of `req.Sources`/`req.Sinks` (its own
connections, after matching) and answers `secret_uses` (name -> "sink
warehouse"); `secretsUsed(ctx, wf)` feeds `missingSecrets` and
`admitSentSecrets`. Preview carries `secret_uses`; `neededSecrets` turns it into
`via`, shown as "Read by sink warehouse".

**Carried connections (carry.go).** With carrying on (peer feature
`carry_connections`), a MatchMissing source/sink that isn't manually mapped
becomes `create` (into[id]=id) unless it has a plain credential
(`configsecrets.IsSensitive` key not a `{{secret|env.}}` ref) -> `blocked`.
`matchRefs(..., carry)` returns `matched{..., conns []ConnectionRow, carried}`;
Preview.Connections lists rows; PromoteOptions.Settings overrides non-secret
keys (`withSettings`, refuses plain credentials and unknown connections).
Submission/Promotion carry `Connections []CarriedConnection`. Receiver:
`admitCarried` validates (max 50, kind, ID, type, no plain creds, another vhost
-> ErrForbidden, existing one dropped = reused); `deploy` runs `createCarried`
(same ID, Active) after `deploySecrets` and before `applyPromoted`. `resolve`
also matches same ID+type. `MoveToSecret` (POST
/api/environments/connections/{kind}/{id}/secret, Editor) creates the secret
(ErrConflict if it exists) and rewrites the key to `{{secret.NAME}}`.
UI: ReleaseConnections.tsx (rows, CreatedSettings, PlainCredentials) in
ReleaseDialog; ReleaseCard says "Approving creates sink X and source Y in vhost".

**Audit 2026-11-14 (deploy audit thread).** Walked end to end on two live
instances with the *setup-created* admin (`vhosts: null`) and a flow in vhost
`hr`. Fixed: `mayPromote` and `MoveToSecret` (transport/http/handler.go) used
`HasVHostAccess` with no Administrator exemption, so that admin got 403 on
preview/send/move-to-secret outside `default`; now `MayUseVHost`. Tests had
hidden it: the handler tests' admin has `VHosts: ["*"]` and flows sat in
`default`, which `HasVHostAccess` always allows. `owner` in handler_test.go's
`users` is the setup-style admin; admin_vhosts_test.go covers it.
`Promotion.Approval` (sender side only) keeps the receiver's approval rule from
the preview (`Preview.Rules.Approval`, already `Rules.For(peer vhost)`), set in
`Promote` and `sendGroup`; ui `sentByMeForAnother` uses it so the sender is not
offered Approve (WaitingRow) nor counted in `waitingApprovals`.
`usePromoteTarget` also reads the sent log: the Deploy tooltip says "vN waits for
approval there" / "vN was undone there" instead of up to date. Browser testing
of two instances needs different hostnames (localhost vs 127.0.0.1): the
session cookie is host-only and the two would overwrite each other. Open UI
proposals (P1-P9: single-admin dead end, matching step contradicts carrying,
three places for one feature, etc.) are in the "Deploy flow audit" Claude Doc.



Simplified deploy (feat/simplify-deploy, after PR #399): P1-P5 of the audit.
Environments is one page, /environments with ?tab=releases|setup (admins see
Setup; default is setup while role is ""); Settings ?tab=environments redirects
there (router.tsx settingsRoute beforeLoad). Roles auto-set on connect: Pair
sets the receiver to production if "", LinkWith sends staging if self.Role ==
"" and persists it after the link saves (setup_test.go). AcceptLinkPage asks
the approver (default any_admin via putRules(withApproval) before the pairing
code). Matching: rows missing there on a carry-capable peer get Travels (no
plain keys) or PlainKeys (connectionConfig + plainKeys); ConnectionMatching
counts travels as ready. ReleaseDialog: SingleSummary one-line "Ready. ...",
checks only when not passing, ReleaseConnections folds non-blocked rows under
"Change settings for X" (each row has data-connection=name for the e2e).

**Vhost renames travel (rename.go).** Renaming a vhost marks each link whose
`TargetVHost` matches with `Link.Rename`; `Watch` sends it at once (kicked via
`renameKick`) and retries every tick. The peer side follows its vhost's approval
rule; a waiting rename is decided under `/api/environments/renames`, or from the
sender with `POST /links/{id}/rename` when `Peer.Decide`. 404/405 from an older
receiver keeps it pending. See `vhost_rename.md`.
