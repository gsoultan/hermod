# AI cost estimates and the answer cache

- **A call is priced when it happens**, by `internal/aibudget` `Record` -> `llm.Cost`, and the cost travels on
  `llm.ChatResponse.Cost`. The trace has no model per token, so it cannot be priced later. `Priced: false` is
  "nobody priced it", not "free": show it as unknown, or "at least" in a total.
- **Counters live in message metadata** (`pkg/comm/transformer/genai/usage`, `_hermod_ai_*`); the trace steps
  carry them and `internal/executions` takes each step's difference. Anything that calls a model outside
  `genai`'s `chat`/`EmbedText` must call `usage.Count` itself, as the agent does: it was missing there and in
  ai_retrieve, and run history showed those steps as having used nothing.
- **A worker has no prices**: `POST /api/worker/ai/usage` answers `{"cost"}`; 204 is an older control plane.
- `storage.AIBudget.Price` tries the exact id, then the id without its snapshot date, then `*`. Providers answer
  with dated ids, not the one asked for.
- **Answer cache** (`genai/answers`, `ask` in `genai/client.go`): in memory because no state store expires keys.
  The cache resolves the connection (`connectionSpec`) before it looks, so a data residency rule that changed
  stops a kept answer too. The key covers vhost, connection with key and fallback, and the whole request; the node re-reads a kept text
  exactly as a fresh one (one write path). A hit still asks `Budget.Allow`, so the kill switch stops it.
- **Estimates** (`genai/estimate`, `genai.Size`, `Registry.EstimateAI`): the node runs its own code in a capture
  context and stops at the call. Only nodes that stop may be in `Size`'s switch; any other would run for real.
  A new single-call AI node should go through `ask`, then be added to `Size` and to `ui/src/lib/aiCost.ts`.
- **An AI preview is billed**, so `TransformationForm` runs it on demand (`previewCallsAI`).
