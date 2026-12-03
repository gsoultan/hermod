# A vhost's own secrets

A vhost holds secrets (`vhost_secrets`), saved from the Secrets page, encrypted
with the crypto master key, read only by that vhost's workflows. Lookup order:
the vhost's store, then the global `secrets.Manager`
([secrets_env_prefix](secrets_env_prefix.md)).

## How a running message knows its vhost

The engine and messages carried no vhost. `Engine.SetVHost` is set by the
registry when it builds a workflow's engine; the runner marks each message it
reads (`hermod.VHostScoped`, an internal field on `DefaultMessage` that is not
data, not metadata, not serialised, copied by `Clone`, cleared by `Reset`).
`registry.runWorkflowNode` copies the mark onto messages a node built from
scratch (`inheritVHost`). The evaluator reads it in `ParseAndEvaluate` — the
only place `secret()`/`env()` have the message; `CallFunction` alone has none
and resolves globally.

A template resolved with *no* message cannot be scoped. `panmail_providers`
resolved its gateway and key with `ResolveTemplate(x, nil)` on purpose, so row
data cannot choose them; it now uses `ResolveTemplateScoped(x, msg)`, which
still reads no row data but knows the vhost. Any other "resolve against nil"
call site has the same gap.

## The preview check is the one that matters

The API never returns a value (`VHostSecret.Value` is `json:"-"`), but a preview
shows what an expression produced. `mayPreviewVHost` in
`internal/workflow/transport/http/workflow.go` gates Test, Live Preview, Run
Simulation, Test-by-ID and node unit tests: without it an Editor of vhost B
names vhost A in the request and reads A's secret off the panel. Run Simulation
takes the vhost from the *request's* workflow, which is the caller's own claim.

Not a bug, and stated in SECURITY.md: someone who may author a workflow in a
vhost can see that vhost's secrets in a preview. Write-only protects the stored
value, not a value in use.

## Decisions and their reasons

- **`default` is not a row.** `HasVHostAccess` lets everyone into `""`, `all`
  and `default`, so the API authorises with that rule and does not require the
  vhost to exist; only `""`/`all` are refused. A "404 for an unknown vhost"
  would lock the default vhost out.
- **Row id is `vhost + "/" + name`.** A secret name cannot hold a slash, so the
  last one always separates them even if the vhost's name has one; and one TEXT
  key is what every SQL dialect here accepts.
- **A store error is not a fall-through** to the global manager: it may hold a
  different value under the same name.
- **Schema version not bumped.** Standalone table; a rollback loses the
  feature, it does not misread data (note in `schema_downgrade_test.go`).
- **Pebble has no vhosts**, so no vhost secrets; the API answers 501 there.
- **A remote worker** reads a value through
  `GET /api/worker/vhosts/{vhost}/secrets/{name}`, which answers a `worker:`
  principal only — not even an Administrator.

## Known gaps

- The connector endpoints that take a `factory.SourceConfig`/`SinkConfig`
  (test, discover, sample, query, speed check) checks `AllowConnectorVHost`
  first, then resolves the config's references in that vhost. That check is
  what stops an Editor naming another vhost and pointing the connector at
  their own server to receive its secret as the password. The vhost is the
  client's claim, so a new endpoint must check it the same way.
- **The client must send the vhost.** `SQLQueryBuilder` sent `{type, config}`
  only, so its Run failed with `unresolved reference(s): secret ...` while Test
  Connection (which posts the whole source, vhost included) passed. It now
  takes a `vhost` prop; its three callers pass `selectedSource?.vhost`.
- `Registry.GetDB(ctx, type, vhost, config)` takes the vhost, and `dbPoolKey`
  hashes it: the same `{{secret.DB_HOST}}` text is a different database in a
  different vhost, and a pool keyed on the config alone would be shared.
- The Secrets page searches by name in the browser: `GET /api/vhosts/{vhost}/secrets`
  returns every name in one response, so there is no server-side `search`. With
  "All vhosts" selected and nothing picked, it lists every vhost's secrets
  together (one request per vhost, a Virtual host column) and the search covers
  them all; rotate and delete act on the row's own vhost. Adding still needs a
  vhost picked. It used to show only "Choose a virtual host" and no search box,
  which read as "there is no search". The
  Schema registry tab (`SchemasPage`) does the same over name, type and id, since
  `/api/schemas` is unpaged too. Both use `FilterBar` like the paged lists, and
  a search with no hits says so instead of showing the "nothing here yet" state.
- A vhost rename moves nothing (sources, sinks, workflows and secrets all key on
  the name); pre-existing.
- The MongoDB store's tests are integration-tagged and were not run locally.

Tests: `pkg/comm/message/vhost_scope_test.go`, `pkg/security/secrets/vhost_test.go`,
`TestSecretFunctionsAnswerForTheMessagesVHost` (evaluator),
`internal/storage/sql/vhost_secrets_test.go`,
`internal/engine/registry/vhost_secrets_test.go`,
`internal/engine/registry/db_vhost_secrets_test.go`,
`internal/discovery/service/execute_sql_vhost_test.go`, `ui/__tests__/sqlBuilderVHost.test.tsx`,
`internal/auth/transport/http/vhost_secrets_test.go`,
`internal/workflow/transport/http/vhost_secret_preview_test.go`,
`ui/__tests__/vhost_secrets_e2e.spec.ts`.
