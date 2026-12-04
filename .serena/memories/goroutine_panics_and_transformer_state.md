### Panics on side goroutines, and state in shared transformers

**A goroutine is outside every recover but its own.** The traversal recovers a node's
panic as that record's error (see reliability_policy), but only on its own goroutine. Two
engine paths read or transform on goroutines of their own and each carries a recover:

- `TransformationNode.runParallelPipeline` (nodes/core/transformation.go): each step's
  goroutine turns a panic into `errs[i]`, "parallel step N (type) panicked".
- `multiSource` reader goroutines (registry_routing.go) read through `readSubSource`, which
  turns a panic in `Source.Read` into a read error; that source backs off, siblings run.

Before, either panic ended the whole process. A new `go` statement on a per-message or
per-source path needs the same.

**Pipeline steps that are not valid JSON are an error** (`pipelineSteps`), not a silent
pass-through. Empty steps still pass through.

**Transformers are process-wide singletons** (`transformer.Register` stores one instance;
`Get` returns it to every workflow). State a transformer keeps must be keyed by workflow and
node, and must be evicted. The transformation node puts only `NodeIDKey` in the context
(`WorkflowIDKey` is set for `ml_predict` alone, transformation.go); the workflow comes from
the message's `_hermod_workflow_id` metadata, stamped by the engine's router. Node IDs
(`node_<Date.now()>`) survive duplicating or promoting a workflow, so node ID alone is shared
by the copies. `aggregate` and `rate_limit` both read the metadata first, ctx `WorkflowIDKey`
as fallback.

- `aggregate` persisted keys: `agg:<workflow>:<node>:<field>:<group>[:t:<unix>|:s:<i>]`.
  Before per-workflow keys the workflow part was empty. `loadSaved` falls back to that
  legacy key when the workflow's key is missing, and does not delete it: copies of a
  workflow shared it, so each carries it over. Legacy running totals stay in the store.

- `aggregate`: each state has `expires` (tumbling/sliding window end, session last+gap; zero
  for a running total). `sweep` runs at most once per min(max(window,1s),1m), drops expired
  states from memory and, for the calling node's own persisted states, from the state
  store. `dead` (set under the state's mu) makes a Transform that raced the sweep reload.
- `rate_limit`: limiters keyed `workflow:node:keyvalue` from the message's workflow (they
  used to be shared by every workflow, "default"), dropped after `rateLimiterIdle` (10m)
  unused, swept once a minute. Burst is `max(1, ceil(burst))`: a burst of 0 (mps < 1, no
  burst) made `Wait` fail every record.

Both take a `now func() time.Time` for tests.
