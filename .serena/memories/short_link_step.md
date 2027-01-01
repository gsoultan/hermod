# Short Link step (`short_link`)

`pkg/comm/transformer/lookup/short_link.go`, form `enrichment/ShortLinkConfig.tsx`. Makes a link on
a `gsoultan/short` server through `github.com/gsoultan/short-sdk/go` (its own module, tags `go/vX`)
and writes the short address to `targetField` (default `short_url`).

- **Idempotency is the request id.** `requestID` hashes the message id, `_fanout_index`, and the
  url, alias, host, password and days. Each part is there for a reason: a polled row keeps its
  message id when it changes, and Explode/Foreach clones share their message's id. Nested fan-outs
  only keep the inner index. No message id means no request id, so the SDK makes a random one.
  The expiry *time* is left out because it moves with the clock; the number of days is in.
- **A preview makes no link** (`sqlutil.Sandboxed`). It reads one page of links to check the server
  and key, at most once a minute per client, and writes a stand-in address.
- **Errors:** SDK `*short.Error` 429/503 is `hermod.Busy` (the SDK does not expose Retry-After),
  other <500 is `ErrPermanent`, the rest is left to the node's retry. `onLinkError: original` never
  covers settings, 401/403 or busy. It is not `onError`: the editor writes the node's own
  fail/continue/drop there for every transformation (`registry.go`).
- **Empty tokens are refused** (`evaluator.EmptyTokens`), except an alias or host that is empty
  altogether.
- `apiKey` and `password` are in `nodeclean.credentialFields`.
- Tests run against a fake server speaking the SDK's wire format, not a real short server.
