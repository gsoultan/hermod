### Transformers are shared singletons; scripts are bounded

`transformer.Register` holds one instance per type for every workflow and node, so any state a
transformer keeps (a limiter, a baseline, a random generator, a cache) is shared by all of them
unless it is keyed otherwise.

- **Key per-node state by workflow and node.** Take the workflow from the record's
  `_hermod_workflow_id` metadata (stamped by the router in `registry_workflow.go` as a message
  enters a workflow), falling back to `hermod.WorkflowIDKey`. The transformation node puts only
  `NodeIDKey` in the context; `WorkflowIDKey` is set for `ml_predict` alone, so state keyed by
  `ctx.Value(hermod.WorkflowIDKey)` alone gets "" in production. Node ids are
  `node_<Date.now()>` and survive duplicating or promoting a workflow, so node id alone collides.
  `features/rolling.go` and `advanced/stat_validator.go` (`baselineScope`) do it this way.
- **Anything on the shared instance must be safe for concurrent use.** Sampling used a
  `*math/rand.Rand` (not safe; can panic when corrupted); it uses `math/rand/v2`'s top level now.
- **Lua and WASM runs are bounded** (`advanced/script_limit.go`): `scriptRunLimit` (30s) per
  record, on top of the workflow's context. Lua: `L.SetContext`, removed before the state returns
  to the pool. WASM: the runtime has `WithCloseOnContextDone(true)`, and each record instantiates
  with `WithName("")`, since wazero refuses a second live instance of a named module.
- MySQL/MariaDB DSNs from connector fields are built by `mysql.Config.FormatDSN`
  (`factory/mysql_dsn.go`); the driver never unescapes the user or password, so escaping them
  changes the password.
- Polling social sources (Discord, Slack, LinkedIn, Instagram, Facebook, X, TikTok) loop in
  `Read` over `poll`, which answers `errNothingNew` for an empty poll; `Read` used to call itself.
