# Viewers simulate saved workflows

A Viewer may run the test simulation and see a step's settings, on the workflow details page.

- `POST /api/workflows/{id}/test` (`TestWorkflowByID`) is guarded by `inVHost` only, not
  `EditorOnly`: it simulates the workflow as stored. It is listed in
  `unguardedMutatingRoutes` (`internal/api/handlers/route_guard_test.go`) with that reason.
- `POST /api/workflows/test` stays `EditorOnly`: the graph is the caller's own, so it could
  run any SQL or API call the vhost's connections reach.
- Both routes build seeds with `simulationRequest.input(nodes)` (shared `message` and
  per-source `messages`; only the workflow's own source nodes are seeded).
- The UI's `useSimulation(sources, savedWorkflowId)` calls the by-id route when given an id;
  the details page always passes it. The editor does not.
- Gate on "any signed-in role", never on `role === Viewer`, so roles between Viewer and
  Editor inherit it.

## A simulation must write nothing

`sqlutil.Sandboxed(ctx)` is how a node knows it is in a preview or dry run. SQL is rolled
back by the sandbox; anything else that writes must check it itself:

- sequential sink (`nodes/core/sink.go`): no write, returns `success` (an empty branch
  would take the error edge too).
- approval (`nodes/control/approval.go`): no approval record, returns `pending`.
- `redis_set`: settings validated, no write.
- `browser_robot`: settings checked, opens no browser.
- `short_link`: reads from the server to check the key, makes no link.

Still not side-effect free: `api_lookup`, AI / GenAI steps and WASM module fetches make
their outbound calls in a preview. A new node that writes outside a database needs its own
`Sandboxed` gate and a test.

Tests: `viewer_simulation_test.go` (handler), `*_preview_test.go` next to each node,
`ui/src/__tests__/viewSimulation.test.tsx`.

## Read-only step settings

`NodeDetailsModal` wraps `WorkflowNodeSettingsModal` with `readOnly`: the forms sit in a
disabled `<fieldset>`, so every field and button inside is disabled, and Done / Remove are
replaced by Close. `DetailFlowCanvas` `onOpenNode` opens it on a card click that is not on a
control in the card.
