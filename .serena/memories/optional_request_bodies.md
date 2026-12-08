# Optional request bodies: never trust ContentLength

An endpoint whose JSON body may be left out (approve, reject, sent/{id}/approve,
rename decisions, source snapshot) decodes it with
`handlers.DecodeOptionalJSONBody` (internal/api/handlers/preview.go): an empty
body leaves the target as it is. It reads the body to find out.

**Why.** These handlers used to skip decoding only when `r.ContentLength == 0`.
Behind Cloudflare Tunnel (production's real setup) cloudflared forwards an empty
POST chunked, so the origin sees ContentLength -1, decoded nothing, and answered
400 `{"error":"EOF"}`; the UI showed a toast "Not done / EOF" on Approve. The
snapshot endpoint's `ContentLength > 0` check silently dropped the tables asked
for in the same situation.

`DecodeJSONBody` (required body) now says "the request has no body; it needs
JSON" instead of the decoder's bare "EOF".

Tests send `TransferEncoding: chunked` with an empty body to reproduce it
(`callChunked` in internal/environment/transport/http/empty_body_test.go). A
plain httptest client always sends Content-Length 0 and hides the bug.
