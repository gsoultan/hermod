# AI automation

Hermod workflows can call language models from Anthropic (Claude), OpenAI (ChatGPT), Google (Gemini),
DeepSeek, Mistral, Groq, OpenRouter, Together, xAI, Amazon Bedrock, Google Vertex AI, a local Ollama, or any OpenAI-compatible endpoint.
This page covers the AI nodes, the agent, retrieval, run history, the MCP server, the workflow builder and
self-healing proposals.

## Connections and keys

An AI node either names one of the vhost's [saved AI connections](#saved-ai-connections) or holds the
connection settings itself. Every AI node takes the same ones:

| Setting | Meaning |
|---|---|
| `connection` | The name of a saved AI connection of the workflow's vhost. `model` then overrides the connection's model, and every other connection setting of the node is ignored. |
| `provider` | `anthropic` (alias `claude`), `openai` (alias `chatgpt`), `gemini` (alias `google`), `deepseek`, `mistral`, `groq`, `openrouter`, `together`, `xai`, `bedrock` (alias `aws_bedrock`), `vertex` (alias `vertex_ai`), `ollama`, `mimir`, `openai_compatible` |
| `model` | The provider's model id. `anthropic` defaults to `claude-opus-5-5`; the others need one. |
| `apiKey` | A vhost secret reference: `{{secret.ANTHROPIC_API_KEY}}`. |
| `baseUrl` | Required for `openai_compatible` (its API root) and for `mimir` (the mimir server's address; `/v1` is added); optional elsewhere. |
| `region`, `accessKeyId`, `project` | For [Bedrock and Vertex](#amazon-bedrock-and-google-vertex-ai). |
| `fallbackConnection`, or `fallbackProvider`, `fallbackModel`, `fallbackApiKey`, `fallbackBaseUrl`, `fallbackRegion`, `fallbackAccessKeyId`, `fallbackProject` | Used when the primary is unavailable (rate limit, server error, refusal), never for a bad request. |
| `maxConcurrency`, `maxTokens`, `temperature`, `timeout` | Per-node limits. With a saved connection, `maxConcurrency` is the connection's. `timeout` defaults to 60s. |

A `mimir` connection speaks to the server's OpenAI-compatible API: `model` is a language model the
server serves, or a collection's API name to chat with that collection's documents, and `apiKey` is a
`mimir_...` key. Embeddings work the same way.

`apiKey`, `baseUrl` and the fallback key are resolved against the vhost's secrets only. Message data cannot
choose them, so a record cannot redirect a call or pick a credential. A key typed in as plain text works, but
validation warns about it and an exported workflow has it replaced with `[REDACTED]`.

Before data leaves Hermod, `inputFields` limits which fields are sent, `maskFields` replaces named fields with
`[REDACTED]`, and `maskPII` masks card numbers, US social security numbers, IP addresses, emails and phone numbers. Calls retry on rate
limits and server errors with backoff, honouring `Retry-After`.

### Amazon Bedrock and Google Vertex AI

Both run models inside your own cloud account, in a region you choose.

| | `bedrock` | `vertex` |
|---|---|---|
| `region` | The AWS region called, such as `eu-central-1`. | The location: a region such as `europe-west1`, `eu`, `us` or `global`. |
| `apiKey` | A secret holding a Bedrock API key. With `accessKeyId`, a secret holding that access key's secret access key. | A secret holding a service account's JSON key. |
| Other | `accessKeyId`, only for an IAM access key. | `project`; empty uses the service account's own project. |
| `model` | A model id or an inference profile id, such as one starting with `eu.`. | The model id. A model that is neither Claude nor Gemini is called through Vertex's OpenAI-compatible API as `publisher/model`. |
| Embeddings | Titan and Cohere models. | Google's embedding models. |

The identity of the machine Hermod runs on (an instance role, application default credentials) is never used,
because every vhost would share it. When a Bedrock or Vertex model does not take a JSON Schema natively, Hermod puts the
schema in the prompt instead, and the reply is validated as usual.

## Saved AI connections

A vhost can save up to 100 AI connections under **Connections > AI connections**. A connection holds a provider,
its address or region, a model, the name of the secret that holds the key, and a limit on calls at once that
every step using it shares (per Hermod process). Steps choose it by name, so a new key, model or address is
changed in one place. Running flows follow a change within 5 seconds.

- The key must be a `{{secret.NAME}}` reference. A key itself is refused, and never repeated in the error.
- A connection belongs to one vhost. A workflow moved, imported or promoted to another vhost uses that vhost's
  connection of the same name, and validation reports it when there is none.
- **Test** sends one small request the way a step would, with the vhost's secrets, budget and residency rule.
- A connection that a workflow uses cannot be deleted. Its name cannot be changed.

The workflow builder takes one as `connection.connection`, and so do mapping suggestions
(`HERMOD_SELF_HEALING_AI_CONNECTION`) and the performance advisor (`HERMOD_ADVISOR_AI_CONNECTION`), which look
the name up in the vhost of the workflow they are about.

### Data residency

An Administrator can limit where a vhost may send data for AI: anywhere (the default), only self-hosted AI
servers, or self-hosted servers and named regions. A region is written as the cloud names it
(`eu-central-1`), or as a group (`eu-*`). AWS and Google name regions differently, so Europe is both `eu-*` and
`europe-*`. That includes London and Zurich, which are in Europe but not in the European Union.

Where a provider handles data is worked out from the connection:

| Connection | Counts as |
|---|---|
| A server at a private address or a name only a private network resolves | Self-hosted. Hermod cannot see whether that server passes requests on. |
| Ollama model tagged `cloud` | Unknown, because Ollama runs it on ollama.com. |
| Bedrock | The region, or the group its inference profile covers (`eu.` is `eu-*`, `us.` is `us-*`). `global.` profiles and ARNs are unknown. |
| Vertex | The location; `eu` is `europe-*` and `us` is `us-*`. `global` is unknown. |
| Any other public address | Unknown, unless an Administrator states the location on the saved connection, for example because the contract with the provider says so. |

An unknown place is refused. The rule is checked before every call of every AI step, agent and fallback, also
on remote workers, and a refused call never leaves Hermod. A workflow with a step the rule forbids does not
start and fails validation. When the rule cannot be read, AI calls in that vhost are refused.

Only an Administrator can change the rule or state a location. Once a location is stated, only an Administrator
can change that connection's provider, address, region or key.

Not covered: the vector store of `ai_retrieve`, MCP servers an agent calls, and the features of the
server-wide `OPENAI_API_KEY` assistant that work on typed text alone. Its features that look at a workflow
fall back to the built-in suggestions in a vhost whose rule forbids that provider.

| Endpoint | Role | Purpose |
|---|---|---|
| `GET /api/vhosts/{vhost}/ai/connections` | Viewer | The connections, where each handles data, whether it is allowed and which workflows use it, and the rule. |
| `PUT /api/vhosts/{vhost}/ai/connections/{name}` | Editor | Creates or replaces a connection. |
| `DELETE /api/vhosts/{vhost}/ai/connections/{name}` | Editor | Deletes one no workflow uses (409 otherwise). |
| `POST /api/vhosts/{vhost}/ai/connections/test` | Editor | Tests the connection in the body, saved or not. |
| `PUT /api/vhosts/{vhost}/ai/residency` | Administrator | `{"restricted": true, "regions": ["eu-*", "europe-*"]}`. No regions means self-hosted only. |

The caller must have access to the vhost. Every change and test is written to the audit log.

**Upgrading.** Upgrade the control plane before remote workers: a new worker asks it for these settings and
refuses AI calls until it gets them. **Rolling back** to a release without this feature keeps the data but stops
enforcing the rule, and steps that name a saved connection fail until they are given a provider.

## Nodes

| Node | What it does |
|---|---|
| `ai_prompt` | Sends a prompt (with `{{.field}}` placeholders and, optionally, the record) and writes the answer to `targetField` as text, or as an object when `outputMode` is `json`. |
| `ai_extract` | Extracts fields against a JSON Schema. A reply that does not validate is retried once with the validation errors. |
| `ai_summarize` | Writes a summary to `targetField` (default `summary`). `style` is `paragraph`, `bullets` or `headline`; `length` is how many sentences or bullet points (default 3, at most 20); `focus` says what matters, and `language` is the language to write in (the text's own when empty). Blank text gives an empty summary and no call. An answer cut off by `maxTokens` fails the record instead of leaving half a summary. |
| `ai_translate` | Translates the fields named in `fields` into `targetLanguage`, in one call, and writes each beside the original as `<field>_translated` (`suffix` changes the ending, `replace: true` overwrites the original). `sourceLanguage` and `instructions` are optional. Empty and non-text values are copied as they are. |
| `ai_embed` | Writes an embedding vector of a field or a template. Not available for Anthropic. |
| `ai_classify` | Picks one of the configured labels and routes the record down the edge with that label. Below `threshold` confidence, or for a label it was not offered, it takes the `unsure` edge. |
| `ai_retrieve` | Embeds a query and returns the `topK` closest documents from pgvector or Pinecone. |
| `mimir_ask` | Asks a [mimir-server](https://github.com/gsoultan/mimir-server) document collection a question about the record and writes the answer with the passages it cites, or the passages alone. It takes the server's own `url`, `apiKey` and `collection` rather than the AI connection; see [Ask documents](ml.md#ask-documents-node). |
| `ai_agent` | Pursues a goal with a bounded loop over the tools it is given (see below). |
| `browser_robot` | Works on a website that has no API, by fixed steps or by a model with a goal; what it submits waits for approval. See [Browser robots](browser-robots.md). |

Summarize and Translate used to add an `ai_prompt` node with a preset prompt. Nodes saved that way are still
`ai_prompt` nodes and keep working.

An Approval node can show the person deciding what an earlier AI node wrote: set its `brief` to a template such
as `{{.summary}}`, and the Approvals page shows that text above the raw record.

### Conversation memory

For a chat endpoint, use a [chat source](#chat-trigger), or a webhook source in sync reply mode. A webhook
caller sends `X-Conversation-Id` (1–128 characters of `A-Z a-z 0-9 . _ : -`); Hermod issues one when it is
absent and echoes it back. Set `memory` on an `ai_prompt` node:

```json
{"memory": {"conversationField": "conversation_id", "maxTurns": 10, "ttl": "24h"}}
```

Turns are kept in the engine's state store, so memory needs `StateStore` configured. Each turn is capped at
4 KiB and a conversation at 64 KiB.

## Chat trigger

A `chat` source receives one message of a conversation and answers with the workflow's reply. Put an
`ai_prompt` node with `memory` after it and the chat remembers what was said (the source sets
`conversation_id`, which is where memory looks by default). The source answers with the record field named by
`reply_field`, by default `ai_output`, which is where `ai_prompt` writes its answer.

Each source has its own path, `/api/chat/<name>`, and a `platform`:

| Platform | Receives | Authenticated by | Answers |
|---|---|---|---|
| `web` (default) | `POST /api/chat/<name>` with `{"conversation_id", "message", "user", "metadata"}` | `api_key`, sent as `X-API-Key`; or the public `widget_key`, sent as `?widget_key=` from an origin in `allowed_origins` | In the response |
| `slack` | Events API deliveries (`message`, `app_mention`) | `slack_signing_secret` (`X-Slack-Signature`, five-minute replay window) | `chat.postMessage` with `slack_bot_token`, in the thread the message was in |
| `telegram` | Bot API webhook updates (text messages) | `telegram_secret_token` (`X-Telegram-Bot-Api-Secret-Token`) | A `sendMessage` call in the webhook response; no bot token needed |

A chat source with no credential for its platform answers nobody. Any credential can be a `{{secret.NAME}}`
reference, read from the source's vhost secrets; a reference to a secret that does not exist counts as no
credential.

A web request is answered:

| Status | Body | When |
|---|---|---|
| 200 | `{"id", "status", "conversation_id", "reply"}` | The workflow finished: `delivered`, `completed` (no sink) or `filtered`. |
| 202 | `{"id", "status": "pending", "conversation_id"}` | `response_timeout` (default 30s, at most 5m) ran out. The message is still the workflow's; do not resend it. |
| 502 | `{"id", "status", "conversation_id", "error"}` | The workflow failed. The cause is in the run history, not in the answer. |
| 400, 401, 403, 404, 413, 429, 503 | `{"error"}` | A bad request, a wrong or missing credential, an origin not allowed, no such chat, a body over 16 KiB, the rate limit, or the workflow not running. |

`conversation_id` is optional; without one a new conversation starts and its id comes back to send next time.
`message` is at most 4 KiB, the size memory keeps of a turn. `rate_limit` (default 120) is messages per caller
IP per hour on the web platform. There is no poll endpoint for a `pending` answer, as for a sync webhook.

### The web widget

```html
<script src="https://hermod.example.com/api/chat/widget.js" async
        data-endpoint="https://hermod.example.com/api/chat/support"
        data-widget-key="PUBLIC_WIDGET_KEY"
        data-title="Support"></script>
```

The widget key is public: anyone can read it from the page, so it is accepted only with an `Origin` in the
source's `allowed_origins` (exact `scheme://host[:port]`, comma-separated; `*` is not accepted), and the answer
carries `Access-Control-Allow-Origin` for that origin only. It is not a Hermod credential and cannot call
anything else. A script outside a browser can send any `Origin`, so the origin list keeps the key from working
on other sites, and `rate_limit` and the model's own limits are what bound its cost. The script has no dependencies, uses no `eval`, inline styles or `innerHTML`, and posts a simple
`text/plain` request without cookies, so the embedding page needs only `script-src` and `connect-src` for the
Hermod host. The conversation lasts as long as the browser tab.

### Slack

Create a Slack app with the `chat:write` scope, set Event Subscriptions' Request URL to the source's URL and
subscribe to `message.im` (and `app_mention` for channels). Slack expects an answer within three seconds, so
the source acknowledges at once and posts the reply when the workflow has it. Slack's retries are acknowledged
and ignored, the bot's own messages and edits are ignored, and a message's conversation is
`slack:<team>:<channel>[:<thread>]`.

### Telegram

Register the source as the bot's webhook with a secret token:
`https://api.telegram.org/bot<token>/setWebhook?url=<source URL>&secret_token=<telegram_secret_token>`. A
conversation is `telegram:<chat id>`. An answer that is not ready within `response_timeout` is not sent.

## The agent

`ai_agent` takes a `goal`, an optional `system` prompt and a list of `tools`. Limits: `maxSteps` (default 5,
at most 20), `maxTotalTokens` (default 50,000, at most 1,000,000), `timeout` (default 2m, at most 10m). The
answer goes to `ai_agent_answer` and the full transcript (steps, tool calls, results, token usage) to
`ai_agent_transcript`, which the Approvals page and the debugger display.

Tool kinds:

| Kind | Does | Approval |
|---|---|---|
| `db_lookup`, `api_lookup`, `ai_retrieve` | Runs that lookup with the node's fixed `config`; the model fills only the declared `parameters`. | Only when marked `write: true`. |
| `ml_predict` | Runs the vhost's model named in `config.model` on the declared `parameters`, which must be the model's features. See [ml.md](ml.md#mcp-clients). | Only when marked `write: true`. |
| `sink` | Writes to a sink node (`nodeId`) of the same workflow. | Always, unless `requireApproval: false`. |
| `mcp` | Calls one named `tool` of a remote MCP server (`server.url`, `server.headers`). | Unless the tool sets `write: false` **and** the server marks it read-only, or `requireApproval: false`. |

What the agent can do is fixed by the workflow, not by the data:

- The model can call only the tools in the node's list. Any other call gets an error result and runs nothing.
- Record data reaches the model only as data inside the user turn, never in the system prompt.
- A tool call that needs approval suspends the record and creates an approval showing the exact call. It runs
  once after approval and never after rejection. An approval can be decided once, and only by users with
  access to the workflow's vhost.

## Run history and manual runs

| Endpoint | Role | Purpose |
|---|---|---|
| `GET /api/workflows/{id}/executions?limit=&before=` | Viewer | Recent runs with status, duration, step and error counts, and AI tokens and cost. |
| `GET /api/workflows/{id}/executions/{run_id}` | Viewer | One run with each step's output. |
| `POST /api/workflows/{id}/executions/{run_id}/replay` | Editor | Runs the recorded input again. |
| `POST /api/workflows/{id}/run` | Editor | Runs the workflow once with `{"message": {...}, "source_node_id": "..."}`. Sinks really write. |

Live runs appear when the workflow's trace sample rate is above 0; manual runs are always traced.

A run's duration is the wall-clock time from the moment its message arrived to the moment its last step
finished. A step's duration is that step's own time, including any wait for a free connection; a sink step
covers every attempt and the waits between retries. The built-in `router` step and a pipeline's sub-steps
overlap the steps inside them, so adding up the steps of a run counts some time twice.

Any node can retry on its own: `config.retry = {"maxAttempts": 3, "backoff": "1s", "maxBackoff": "30s",
"on": "<error regexp>"}`. After the last attempt the record goes to the dead-letter queue as before. A failure the
node marks permanent (`hermod.ErrPermanent`, e.g. a refusal Metis Decision got from Metis) is not retried.

AI calls are counted in `hermod_ai_calls_total`, `hermod_ai_tokens_total` and
`hermod_ai_call_duration_seconds`, labelled by provider, model and outcome. Prompts and keys are never labels.

## What a call costs

Once a vhost has [prices](#budgets-and-the-kill-switch), every call is priced when it happens:

- **In the run history.** A run and each of its steps show tokens and cost, the agent's calls and the embeddings
  of Retrieve included. When only some calls had a price, the total reads "at least".
- **In the record**, when the node sets `usageField`: `provider`, `model`, `input_tokens`, `output_tokens`,
  `latency_ms`, `cached`, and, when priced, `cost` and `currency`. The agent's transcript has `cost` too.
- **In `hermod_ai_cost_total{provider,model,currency}`**, on the process that holds the prices: a remote
  worker's calls are counted by its control plane, which also tells the worker the cost for its run history.

A price set after a run does not change what that run shows. Costs are estimates from your own price list, not the provider's
invoice: discounts, cached input and batch rates are not known to Hermod.

**Before a preview.** A preview of an AI node is a real, billed call, so the editor makes it only when **Run
Preview** is pressed, never after an edit. For AI Prompt, Extract, Summarize, Translate and Embed it shows beforehand what one run costs: from the
input alone to the longest answer `maxTokens` allows. The input is counted from the text of the real request (about
four characters a token, one a character outside ASCII), so it is a guide, not the provider's count. The
second attempt of Extract and Translate, made when an answer does not match the schema, is not in the estimate.
`POST /api/transformations/estimate` (Editor) takes the body of a preview and answers with `input_tokens`, `max_output_tokens`,
`min_cost_micros`, `max_cost_micros`, `currency`, `priced` and `cached`. It calls no provider.

## Answer cache

An AI node that is asked the same thing again can give the same answer without another call. It is off by
default. Turn on **Answer cache** in the node's settings:

| Setting | Meaning |
|---|---|
| `cacheAnswers` | `true` keeps the node's answers. |
| `cacheTTL` | How long an answer is used again, as a duration. Default `1h`, at most `168h`. |

It works for AI Prompt, Extract, Summarize, Translate, Classify, Embed and Retrieve's query embedding. The agent keeps no answers:
its tools read live data.

- **The same question** means the same vhost, connection, key, model, limits, temperature, instructions and
  data. Any difference is another question. A node with conversation memory rarely asks the same twice.
- **Only good answers are kept**: not one cut off at `maxTokens`, not one that fails the schema, and not one a
  fallback provider gave while the main one was down.
- **A kept answer costs nothing** and is not a call: it adds nothing to the budget's usage. The run history shows it as
  "from cache", and it is counted in `hermod_ai_cache_hits_total{provider,model}`.
- **Budgets still apply.** With the kill switch on or a budget spent, a node is refused even when its answer is
  in the cache.
- **Kept in memory only**, on each replica by itself: at most 10,000 answers and 64 MiB, the least recently
  used dropped first, none over 256 KiB. A restart empties it.

With a temperature above 0 the provider would vary its answers; the cache repeats the first one.

## Budgets and the kill switch

Each vhost can limit what its AI nodes and agents spend, on the **AI Budget** page or through the API. A limit
of 0 (or none) is no limit.

- **Monthly budget** for the whole vhost, in tokens (input plus output), in cost, or both.
- **Workflow caps**: a monthly token or cost limit for one workflow, inside the vhost's.
- **Prices** per million input and output tokens, per model. Hermod holds no price list. Model `*` prices every
  model the list does not name, and a cost limit cannot be saved without it, so no call goes uncounted. The
  currency is only a label. A dated version of a model (`name-2026-11-01`, `name-20261101`) has the price of
  `name` unless it is listed itself.
- **Kill switch**: while it is on, every AI call in the vhost is refused. It keeps the limits and the usage.

Months are calendar months in UTC. Usage is stored in the `ai_budgets` and `ai_usage` tables (SQL) or
collections (MongoDB). Every replica shares it, and it survives a restart. It is added atomically after each
call that answers.

**Enforcement.** Every model call made through the AI connections is checked against its vhost and workflow:
AI Prompt, Extract, Embed, Classify, Retrieve and the agent, embeddings included, and also the workflow builder and
self-healing mapping suggestions, which count against the vhost only. A refused call never reaches
the provider. It fails with an error that starts with `AI budget:` and names the limit (`ai_disabled`,
`vhost_tokens`, `vhost_cost`, `workflow_tokens`, `workflow_cost` or `budget_unavailable`), and the record takes
the node's error branch.

- **Fails closed.** If the budget cannot be read, calls in that vhost are refused (`budget_unavailable`) rather
  than let through.
- **Can overshoot.** A call is checked before it is made and counted after it answers. The call that crosses a
  limit is let through and only the next one is refused, so a month can end slightly over, by about one call
  per concurrently running node.
- **Takes up to 5 seconds to reach every replica.** Each replica reads a budget at most every 5 seconds. A
  change applies at once on the replica that saved it and within 5 seconds on the others; the kill switch
  included.
- **Remote workers** ask the control plane before each call and report usage afterwards
  (`POST /api/worker/ai/check` and `/api/worker/ai/usage`, worker tokens only). A worker that cannot reach it
  refuses the call.

Not covered: the legacy AI Enrichment and AI Mapper nodes and the `OPENAI_API_KEY`-based optimizer, which call
their provider directly rather than through an AI connection.

**Alerts.** When a scope (the vhost, or one capped workflow) passes 80% of a token or cost limit, Hermod logs
it, counts it in `hermod_ai_budget_warnings_total{vhost,scope,kind}`, and sends a WARN notification through the
notification channels. The alert is sent once per scope, limit kind and month across all replicas. A refused
call is counted in `hermod_ai_budget_blocked_total{vhost,limit}` and in `hermod_ai_calls_total` with outcome
`budget_exceeded`. When a limit is reached, an ERROR notification is sent at most once a minute per replica;
none is sent for the kill switch, which someone turned on deliberately.

| Endpoint | Role | Purpose |
|---|---|---|
| `GET /api/vhosts/{vhost}/ai/budget` | Viewer | The budget, this month's usage of the vhost and of each workflow. |
| `PUT /api/vhosts/{vhost}/ai/budget` | Editor | Replaces the budget: `disabled`, `monthly_tokens`, `monthly_cost`, `currency`, `prices`, `workflows`. |
| `PUT /api/vhosts/{vhost}/ai/kill-switch` | Editor | `{"disabled": true}` stops every AI call in the vhost; `false` lets them through again. The limits are kept. |

The caller must have access to the vhost. Both changes are written to the audit log. Deleting a vhost deletes
its budget and usage.

## Templates

`examples/templates/` has these AI starters. Each reads its keys from the vhost's secrets; its description
lists the ones to set.

| Template | Flow |
|---|---|
| Support triage | Classify, extract, draft a reply, approval, send. |
| Invoice extraction | Read an invoice's fields and store them. |
| CDC anomaly explainer | Explain an unusual change in plain words. |
| Chat assistant | Chat source, AI Prompt with memory, reply. |
| Lead enrichment | New CRM row, company lookup, summary and rating, Salesforce lead update. |
| Knowledge base: keep it in sync | Document changes, cut into pieces, embed, pgvector. |
| Knowledge base: answer questions | Chat source, AI Retrieve, an answer from those documents only. |
| Approval copilot | Change request, a summary of what changes and the risk, approval, webhook. |
| Social listening | Discord posts, mood, count per hour, one translated alert on the fifth negative post. |

### The knowledge base table

Both knowledge base templates use one pgvector table. Create it before starting them:

```sql
CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE kb_chunks (
  id        TEXT PRIMARY KEY,
  doc_id    TEXT NOT NULL,
  title     TEXT,
  content   TEXT NOT NULL,
  embedding VECTOR(1536) NOT NULL
);

CREATE INDEX kb_chunks_doc_id ON kb_chunks (doc_id);
CREATE INDEX kb_chunks_embedding ON kb_chunks USING hnsw (embedding vector_cosine_ops);
```

1536 is the size of OpenAI's `text-embedding-3-small`. For another embedding model, change it here and in the
sink's column mapping, and use the same model in both templates. The sync template reads a `documents` table
with `id`, `title` and `body` columns. When a document changes, its old pieces are deleted before the new ones
are written, so a question asked in between can miss that document.

## MCP server

Hermod serves its workflows to Claude, ChatGPT and other MCP clients at `/api/mcp` (Streamable HTTP). Clients
authenticate like any API caller. Only workflows tagged `mcp` are exposed, and only within the caller's vhosts.

| Tool | Returns |
|---|---|
| `list_workflows` | The exposed workflows and whether each can be run and replies with a result. |
| `get_workflow_status` | Status, processed and error counts, lag. |
| `run_workflow` (Editor) | Runs the workflow with `input`. A webhook source in sync reply mode returns the workflow's reply. |
| `predict_<model>` | One prediction from a model an Editor exposed to MCP, with the model's features as arguments. Read-only. See [ml.md](ml.md#mcp-clients). |

## Describe an automation

`POST /api/ai/build-workflow` (Editor) turns a description into a draft workflow using a connection you name:
one saved in the vhost, or a provider whose key is a `{{secret.NAME}}` reference. The draft only uses node types this build can run and the
vhost's own sources and sinks, is checked by the workflow validator, and is returned with its issues. It is
never saved or started.

## Self-healing proposals

When a workflow keeps failing, Hermod proposes a configuration change (for example more retries) instead of
making it. Proposals are listed at `GET /api/workflows/{id}/proposals` and applied with
`POST .../proposals/{pid}/approve` (Editor), which checks the workflow has not changed since, validates the
result and records a new version that can be rolled back. Safe Mode and batch-size changes are recommended,
never applied.

Mapping suggestions are off unless `HERMOD_SELF_HEALING_AI_PROVIDER` is set (with `_MODEL`, `_BASE_URL` and
`_API_KEY`, the key as a secret reference), or `HERMOD_SELF_HEALING_AI_CONNECTION` names a saved AI connection; sample values are PII-masked before they are sent.
