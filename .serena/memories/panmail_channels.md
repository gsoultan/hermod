# panmail: one sink, four channels (email, push, WhatsApp, Telegram)

The panmail sink's `channel` key picks what a message becomes: `email` (also
blank — every sink saved before channels existed), `push` (FCM through the
gateway's PushService) or `whatsapp` (an approved template through its
WhatsAppService). Needs panmail-sdk v0.1.5+ (`SendPush`, `SendWhatsApp`).

Shared across channels: gateway url, api key, provider id, allowlist, client
cache, Ping (/readyz), retries, timeout and the local idempotency claim. The
provider id means a different thing per channel (email provider / FCM push
provider / WhatsApp number), and the api key needs `email:send`, `push:send`
or `whatsapp:send`.

## How the code is split

`outgoing` (`pkg/comm/sink/panmail/outgoing.go`) is one rendered send:
`emailOut`, `pushOut`, `whatsAppOut`. `Write` renders it, resolves the client,
then runs the same claim logic (`writeGuarded` / `writeUnguarded`) for all
three. `pushPlan` / `whatsAppPlan` are the channel config checked in `New`, so
a config that could never send is refused at save.

## Keys: the one rule that must not drift

- The **email** key derivation is byte-for-byte what it was before channels
  (`emailOut.identity`, prefix `panmail:`). Changing it orphans every claim in a
  store and re-mails those messages. `TestIdempotencyKey_EmailKeyIsUnchangedByChannels`
  pins it by hand-writing the old derivation; verified by mutation.
- **Push and WhatsApp require a key** (the SDK refuses without one, ≤200 bytes).
  The derived key (hash of the JSON of the rendered send + msg id, plus gateway
  when routed) is therefore forwarded even with duplicate suppression off.
  It is stable, so the gateway answers a retry after an unknown outcome with the
  first send — the unguarded error says so instead of warning of a duplicate.
  A key template that renders something the gateway would refuse is hashed,
  not dropped (`channelGatewayKey`).
- A gateway `duplicate: true` answer sets `LastWriteIdempotent` dedup.

## JSON fields are parsed at New, values rendered one by one

`push_data_json`, `metadata_json` (push/WhatsApp only) and
`whatsapp_buttons_json` are parsed as JSON when the sink is built; each string
value is a template rendered on its own (`fieldTemplates`). Rendering the whole
JSON and then parsing it breaks on a row value containing a quote — a
permanent failure no retry fixes.

## WhatsApp specifics

- `whatsapp_values` is **one value per line** (values can hold commas), filling
  `{{1}}`, `{{2}}`… in order. Values and the customer name have their whitespace
  folded (`strings.Fields`), because WhatsApp refuses a line break, tab or run of
  spaces permanently.
- Header params come from `whatsapp_header_url` → `url` and
  `whatsapp_header_filename` → `filename`. They are dropped when the header
  format (for that row) is empty.
- Buttons: index, type and value are each templates; a button whose value
  renders empty is left out, so one list serves every template a templated id
  picks.

## Choices can be variables

Platform, Android priority, TTL, WhatsApp mode and header format are a
`choice[T]` (`choice.go`): a fixed value is checked at `New`, a templated one is
checked per message before anything is sent. TTL is a string — a Go duration in
whole seconds or a bare number of seconds. The UI renders them with
`PanmailChoice` (an Autocomplete), so a variable can be typed.
- `whatsapp_to` and `push_tokens` are comma-split after rendering, like email
  recipients; an empty rendering is refused, not sent.

## Config keys and the UI

Factory keys are read in `internal/factory/panmail_channels.go`
(`panmailChannelConfig`), passed through as typed; `push_ttl` that does not
parse is refused by the sink, not read as zero. `TestPanmailFormMatchesTheKeysTheFactoryReads` reads every
`ui/src/components/workflow/Sink/Panmail*.tsx` for `updateConfig('key'` and the
factory source for the keys it reads, and fails in both directions — keep
`updateConfig` keys string literals and new form files under that glob.

The form is bordered `PanmailSection`s (Gateway, then the channel's own
sections, then Reliability). Message fields use Mantine's `TextInput`, not the
secret-picker one, so paired fields line up; gateway URL, key, provider and the
store DSN keep the picker. `PanmailSinkConfig` (channel SegmentedControl, vertical under 36em),
`PanmailPushFields` (target picker clears the other two targets — FCM takes
exactly one), `PanmailWhatsAppFields` (numbered `{{n}}` preview of the values).
`connectorRequirements.ts` gates `from`/`to` on email, one push target
(`push_tokens` with aliases `push_topic`/`push_condition`) on push, and
`whatsapp_template_id`/`whatsapp_to` on WhatsApp, via `panmailChannel()`.

## Alerts

`NotificationSettings` gains `panmail_push_provider_id`, `panmail_push_topic`,
`panmail_push_tokens` (topic wins when both are set) and
`panmail_whatsapp_provider_id/_template_id/_language/_to`. The WhatsApp alert
template takes `{{1}}` = title, `{{2}}` = message on one line; both channels
clip the message to 900 runes. Each alert gets a **random** key: a key derived
from the words would make the gateway answer the next identical alert (after the
5-minute dedupe window) with the earlier one for a day. `Test` reports
`panmail_push` and `panmail_whatsapp`; `credentials_test.go` covers both for
credential leaks. Dead-letter digests stay email-only.

Not done: the `panmail_providers` lookup lists email providers only — the SDK
leaves push providers and WhatsApp numbers to the console API.

## Send and Record step (`send_record`)

`pkg/comm/transformer/lookup/send_record.go` sends the record through a saved
connection and writes the provider's answer under `targetField` (default
`sent`) so a later sink can store it. Config: `sinkId`, `targetField`,
`onRefusal` (`fail` | `record`). It is **not** `onError`: the registry applies a
generic node `onError` itself, and the two collided. A preview
(`sqlutil.Sandboxed`) never sends; it writes `{ok:true, preview:true}`.

The step reaches the connection through `Registry.ReceiptSender(ctx, vhost,
id)` (`internal/engine/registry/receipt_senders.go`): refuses another vhost's
sink, caches the built sink per id until its saved config changes, and builds
it with `factory.CreateSinkForStep` (no tracing/retry decorators, since the
step's own retry is the workflow's). Only sinks implementing
`lookup.ReceiptSender` qualify: panmail (`Sink.SendReceipt`, built on
`Sink.Send` returning `Receipt`) and Telegram (`SendReceipt`: message_id,
chat_id, thread_id, date). The panmail gateway and SDK have no Telegram, so
Telegram goes through Hermod's own bot sink.

Receipt fields: `ok, channel, message_id, status, duplicate, suppressed,
deliveries[]` (each `id, target, platform, outcome, status, error_code,
error_message`), plus `error` when a refusal is recorded. Write uses `Send` too,
so the sink and the step share one send path.

Related: [sink_form_fallthrough_and_panmail](sink_form_fallthrough_and_panmail.md),
[panmail_templated_routing_fields](panmail_templated_routing_fields.md).

## Telegram (fourth channel)

`channel: telegram` sends through the gateway's TelegramService (panmail-sdk
`SendTelegram`, scope `telegram:send`). The provider id is the **bot id**.
Keys are `telegram_*` (`panmailTelegramConfig` in
`internal/factory/panmail_channels.go`): chat ids (comma-split), chat name,
type (text/photo/document/video/audio/voice/animation, may be a variable),
text (caption for a file), parse mode (plain/html/markdownv2, may be a
variable), media url or media id (exactly one for a file), buttons JSON (an
array of rows of `{text,url,callback_data}`; a button rendering empty and a row
left empty are dropped), silent / protect content / disable link preview
(`"true"`), send name.
- The gateway refuses a key starting with `auto:` (its own), so
  `telegramOut.gatewayKey` digests one instead of forwarding it.
- Receipt deliveries: target = chat id, error code = the TELEGRAM_FAILURE_*,
  and `provider_message_id` = Telegram's message id in its chat (a field added
  to `Delivery` for this).
- Send and Record lists a panmail Telegram sink as kind `panmail_telegram`
  (fields message_id, deliveries), distinct from the native `telegram` bot sink.
