# Saved AI connections and the data residency rule

One `ai_settings` row per vhost holds both (`storage.AISettings`, key = vhost
name, `Revision` for optimistic concurrency). Types and rules live in
`pkg/llm/connections`; `internal/aiconnection.Service` reads them with a 5 s
cache and is what the registry, the API and workers share.

## Rules to keep

- **Every AI call passes the residency gate.** `genai.ProviderFor` does it for
  steps (`resolveSpec`). A caller that builds a provider some other way calls
  `genai.CheckResidency` (ai.go, mimirask/ask.go do) or, for the server-wide
  assistant, `ai.SetProviderCheck`. A new AI caller that does neither leaks.
- **Fails closed.** Settings that cannot be read refuse the call. An unknown
  place (`Locate` returns "") is refused when the rule is on.
- **By name, never id**, so export, promotion and vhost moves find the target
  vhost's own connection. Node keys: `connection`, `fallbackConnection`; only
  `model` / `fallbackModel` override it. The UI empties the node's other
  connection keys when one is chosen.
- **The model is part of the place.** A Bedrock prefix (`eu.`, `us.`,
  `global.`) widens it, and an Ollama `:cloud` model leaves the building. A
  declared location never rescues a model known to leave.
- **A declared location is the administrator's word.** `mayDeclare` in the HTTP
  handler stops an Editor pointing such a connection elsewhere.
- Keys are `{{secret.NAME}}` only; validation errors never echo the key.
- Cloud machine identities (instance role, ADC) are deliberately not used:
  every vhost would share them.

## Where things are

- Start and vhost-move checks: `registry.CheckStepSecrets` → `checkAISteps`.
  Editor validation: `aiConnectionIssues`.
- Workers read `GET /api/worker/vhosts/{vhost}/ai/settings`. The control plane
  must be upgraded first.
- UI: `pages/ai/AIConnectionsPage`, `lib/aiConnections.ts` (mirrors
  `Policy.Allows` and `ValidName`), `configs/ai-connection/`. The step form gets
  the list through `AIConnectionsContext`, null while unknown, so it never calls
  a connection missing on a guess.
- Whole path: `ui/__tests__/ai_connections_e2e.spec.ts` (runs its own model
  server). `registry_aiconnections_test.go` is the reachability test.
- Bedrock and Vertex were written from the providers' documentation and tested
  against local servers, not against a live AWS or Google account.
