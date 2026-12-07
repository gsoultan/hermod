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

## Before the save

As soon as the vhost changes, Flow settings lists each connection with its action
and reason, the steps that point at a connection, and the sub-flows that stay. The
plan comes from `POST /api/workflows/{id}/vhost-move` with the editor's unsaved
steps; asking changes nothing.

The save is refused, with the reason shown there, when the new vhost lacks a secret
that a moved or copied connection, or a step, reads.

## The save

`PUT /api/workflows/{id}` plans again on the server (the editor's plan is never
trusted), copies and moves connections, saves the workflow pointed at them, and then
deletes the replaced ones. A failure before the workflow is saved undoes the copies
and moves. A delete that fails afterwards is reported, not fatal. The response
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
`ui/src/lib/vhostMove.ts` and `VHostMovePlan.tsx`.
