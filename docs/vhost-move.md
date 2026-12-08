# Moving a workflow to another vhost

A workflow's virtual host is chosen in **Flow settings → Settings → Where it runs**.
Saving it under another vhost moves the workflow, and also decides what happens to
every connection it uses from the vhost it leaves. Before this, only the workflow
moved: its sources and sinks stayed behind, the new vhost's Connections page did not
list them, its editor opened their steps blank, and the old vhost counted them as
unused.

## What happens to each connection

Transformation steps are part of the workflow and always move with it. A
connection the workflow uses — as a source step, a sink step, or the database of a
lookup, Execute SQL or ML training step — gets one action, in this order:

| Action | When | What the save does |
| --- | --- | --- |
| **Uses the new vhost's** | The new vhost already has a connection of the same kind and type whose settings are identical once each side's secrets are filled in. | The step points at that one. The old connection is deleted if, read again after the save, nothing else uses it. |
| **Copied** | Another workflow, in any vhost, still uses it. | The new vhost gets a copy named `<name> (<vhost>)`; the other workflows keep the original. |
| **Moves** | Nothing else uses it. | It changes vhost and keeps its id. |
| **Stays shared** | See below. | Nothing; the workflow keeps using it across vhosts. |

"Same settings" compares resolved values: `{{secret.DB_HOST}}` can name a different
server in each vhost, so two identical texts are not necessarily the same connection,
and two different texts can be.

### What is never copied

- **A source whose position lives on its record**: a CDC source (PostgreSQL, MySQL,
  MariaDB, SQL Server, Oracle, DB2, MongoDB, Cassandra, ScyllaDB, YugabyteDB,
  ClickHouse with CDC on) or any source with stored state. A copy, or the new
  vhost's look-alike, would read from a different position — skipping or replaying
  changes — and leave the old slot holding WAL. Unshared, it moves; shared, it stays.
- **Linked connections**: a `batch_sql` source and the source it queries, and a
  `txgroup` or `failover` sink and its members. They move together when none is
  shared, and otherwise all stay.

A **sub-flow** a step calls is never moved or copied; the step keeps calling it
where it is.

Connections in a third vhost, `default` included, are left alone.

## What happens to each secret

The secrets in question are the ones the flow will read from the new vhost: those in
its steps, and in connections that are moved or copied. A connection that uses the
new vhost's own, or stays shared in the old one, keeps reading its own vhost's
secrets, so those are left alone. For each one:

| Action | When | What the save does |
| --- | --- | --- |
| **Copied** | The new vhost lacks it, and something left in the old vhost still reads it. | Copies it. The old vhost keeps its copy. |
| **Moves** | The new vhost lacks it, and nothing left in the old vhost reads it. | Copies it, then removes it from the old vhost once the flow is saved. |
| **Already in the new vhost** | The new vhost has one with the same value. | Leaves the new vhost's alone. The old copy is removed if nothing there reads it. |
| **The new vhost's value differs** | The new vhost has one with another value. | The same, so the flow uses the new vhost's value from now on. The row says so, since it may point at another server. |
| **Global** | Neither vhost has it, but a global secret of that name does. | Nothing: it already works in every vhost. |
| **Needs a value** | Neither vhost has it, there is no global one, and the reference has no fallback. | Nothing to copy. The save is refused until a value is added, which Flow settings takes in the row. |

"Nothing reads it" counts every workflow, source and sink in the old vhost (the whole
record is scanned), the vhost's ML models (`TokenSecret`), and `ML_CALLBACK_SECRET`,
which Hermod itself reads. The old copy is removed only after the save, and only if a
fresh check at that moment still finds nothing reading it; if the check fails, it is
kept. A secret the new vhost gained between the plan and the save is never
overwritten. Ticking **Keep a copy in &lt;old vhost&gt;** sends `?keep_secrets=A,B` with
the save and keeps those. Values never reach the browser: the plan carries names only.

## Before the save

As soon as the vhost changes, Flow settings lists each connection with its action
and reason, the steps that point at a connection, and the sub-flows that stay. The
plan comes from `POST /api/workflows/{id}/vhost-move` with the editor's unsaved
steps; asking changes nothing.

Flow settings also lists the secrets, problems first, with a field to add a value for
one neither vhost has. The save is refused while one is missing. If the server still
refuses it, for example because a secret was deleted after the plan was shown, a
dialog lists the missing secrets one per row and nothing is changed.

## Promotion

A promotion route belongs to a vhost, not to a workflow, so the move does not carry
one. Flow settings shows a **Promotion** row from the links and the sent log
(`GET /api/environments/links`, `/sent`):

- **Promotes**: the new vhost has a route; it names where to.
- **Stops here**: it has none, so after the save Promote has nowhere to send the flow.
  An administrator gets **Connect &lt;vhost&gt; to &lt;server&gt;**, which opens **Add
  vhosts** with the vhost ticked; anyone else is told that Promote lets them ask an
  administrator after the save.
- **Already on &lt;server&gt;, in &lt;old vhost&gt;**: the flow was deployed there through
  the old vhost's route. Production matches a workflow by id and keeps it in the vhost it
  lives in, and a send from another vhost's route is refused, so the row says so.

It is a warning: the save is not held up by it.

## The save

`PUT /api/workflows/{id}` plans again on the server (the editor's plan is never
trusted), copies and moves connections, copies secrets, saves the workflow pointed at
them, and then deletes the replaced connections and removes the old secrets that
nothing reads. A failure before the workflow is saved undoes the copies and moves,
secrets included. A delete that fails afterwards is reported, not fatal. The response
carries the result as `vhost_move`, and the editor shows it.

## Afterwards

- **Connections** counts a connection's users in every vhost ("Used by 2 flows · 1
  in another vhost", from `GET /api/connections/usage`), lists under *From other
  vhosts* the shared connections this vhost's flows use, and warns before deleting a
  connection a flow in another vhost needs.
- The editor opens a step whose connection stayed shared in another vhost by
  reading the connection by id.

Code: `internal/workflow/vhostmove` (plan, apply, usage),
`internal/workflow/transport/http/workflow_vhost_move.go` (routes),
`ui/src/lib/vhostMove.ts`, `VHostMovePlan.tsx`, `VHostMoveSecrets.tsx`,
`VHostMovePromotion.tsx` and `MoveRefusedDialog.tsx`.
