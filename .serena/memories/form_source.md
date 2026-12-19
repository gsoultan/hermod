# Form source (internal/forms/transport/http, pkg/comm/source/form)

- Source config is `hermod.StringMap`: the builder saves `fields` as an array and it comes back as
  JSON text. The UI reads it with `formFieldsFromConfig` (ui/src/components/forms/formFields.ts).
  `FormLayoutBuilder` copies its props into state once, so `OtherSourceConfig` mounts it only while open.
- Title/description keys are `form_title`/`form_description` (older forms: `title`/`description`).
- `form.CanonicalPath` is the one spelling of a form path (`/api/forms/<slug>`): the handler, page,
  FormSource, Register/Dispatch all go through it. Compare stored paths only through it.
- Submission pipeline (HandleForm): POST only → find source → rate limit → `readSubmission`
  (MaxBytesReader, `UseNumber`, ≤1000 keys) → honeypot/Turnstile (`BotProtectionCheck` with minMs 0)
  → signed page token (JSON posts too, unless `allow_direct_posts`) (token.go, HMAC of source id + issued + nonce, key from
  JWTSecret, else per-process) → `checkAnswers` (per-type rules, drops unknown keys) → `checkUploads`
  → `checkEmailDomains` → extra params → store → `WakeUpWorkflow`.
- Numbers: JSON number unless a float64 would change the digits, then the text (answers.go `number`).
- Uploads are inline base64 `Upload{name,type,size,sha256,data}`; type by `http.DetectContentType`
  plus a markup sniff; SVG/HTML/XML/JS never accepted.
- Form page: CSP `default-src 'none'; script-src 'self'; frame-ancestors <frameAncestors(cfg)>`;
  Turnstile origin added only when both keys are set. The one script is assets/form.js (go:embed,
  served at /forms/_hermod/form.js): rules, pages, groups, calc, signature, iframe resize.
- Embedding (embed.go): config `embed` ("true") + `embed_origins` (comma list) → frame-ancestors
  `'self' <origins>`; off or empty → `'self'` plus X-Frame-Options SAMEORIGIN. `embedOrigins`
  drops anything not matching `embedOrigin` (https host/`*.`host[:port]; http only localhost):
  the list is written into a header, so the regex is the injection guard. UI mirrors it in
  FormEmbedSettings.tsx (`embedOrigin`). The preview keeps frame-ancestors *.
- Loader assets/embed.js at /forms/_hermod/embed.js (ACAO *, SRI `embedScriptIntegrity`, the UI
  computes the same hash by fetching it). Frame src `/forms/<slug>?embed=1` with sandbox (no
  allow-top-navigation); messages trusted only if e.origin is Hermod's and e.source the frame.
  `?embed=1` adds hidden `hf_embed`; an embedded HTML post is answered by `writeEmbeddedDone`
  (data-redirect/data-target, never a 302); form.js posts hermod-submitted, embed.js fires the
  `hermod:submitted` DOM event and navigates the top page (`embed_redirect` page|frame).
- JSON posts need the signed token too unless `allow_direct_posts` = "true" (when bot protection is on).
- Rules (`dependsOn`/`operator`/`value`) are evaluated in rules.go and mirrored in form.js; the
  server drops answers of hidden fields and skips their required check (`hiddenFields` fixpoint).
- Calculated fields: calc.go is a small recursive-descent evaluator (no eval), mirrored in form.js;
  the server recomputes, never trusts the posted value. Groups post `name.N.col` (group.go).
- Style: style.go parses `form_style` through an allow-list into CSS variables; UI side is
  ui/src/components/forms/formStyle.ts. Preview: preview.go, in-memory, auth-only POST.
- The builder frames the preview with sandbox="allow-scripts allow-forms" (opaque origin). WebKit
  matches CSP 'self' against that opaque origin, so Safari refused form.js by URL there. The
  preview page therefore carries form.js inline, allowed by its sha256 (`formScriptHash`); the
  public page still loads it by URL. form.js must never contain `</script`.
- Live coverage: ui/__tests__/coverage/forms_e2e.spec.ts (FM1–FM5). Vite proxies /forms/ in dev.
- Storage and retention: submissions sit in the platform DB `form_submissions` (uploads inline);
  statuses pending → processing (Read) → completed (Ack). `Registry.purgeFormSubmissions`
  (registry/form_submission_retention.go, from the hourly `purgeRetention`) deletes **completed**
  rows older than `form_submission_retention_days` in `notification_settings` (Settings ›
  Platform; missing/malformed/negative → 30, 0 → keep), via optional `storage.FormSubmissionPurger`
  (SQL + MongoDB; Pebble and the worker API adapter skip). Batches of 100, ≤500 batches a sweep:
  rows carry up to 10 MB each. SQL picks the batch through a derived table (`IN (SELECT id FROM
  (... LIMIT ?) AS batch)`) because MySQL refuses LIMIT in an IN subquery. A row stuck in
  `processing` (crash between Read and Ack) is never purged and never re-read: separate, open.
- Loaded choices: a one/multiple field may carry `options_source` (`internal/forms/options`):
  `kind` static (default) | api | database. `Resolver.Resolve` caches per (vhost, source) for
  `cache_seconds` (default 300) and serves the last good list for 24h when a reload fails;
  `Load` skips the cache (builder Test: `POST /api/form-options/test`, EditorOnly +
  `AllowConnectorVHost`). FormField keeps `loaded`/`loadFailed` (unexported, never saved);
  `choices()` and `offers()` are the one place render and checks read options from.
  Render: failure draws a notice; submission: failure is a 503 (never accept unchecked).
- API: `options.NewClient` dials through `refuseInternal` (loopback, link-local/metadata,
  unspecified, multicast refused on the dialled IP; RFC1918 allowed), no env proxy (it would
  bypass the check), 10s, 1 MB, redirects ≤3. Headers/url/body resolve `{{secret.X}}` for the
  form's vhost; errors go through `httpclient.RedactURLError`; the visitor never sees the reason.
- Database: `GetOrOpenDBByID`; source must be in the form's vhost (else "not found");
  `sqlutil.StatementMayWrite` must say false and the query runs in a ReadOnly tx, rolled back.
  CDC connections are allowed on purpose (once per refresh, not per message).
- Preview sends `vhost`; it is kept beside the preview's config under `previewVHostKey`.
  UI: `OptionsSourceEditor.tsx` + `optionsSource.ts`; builder gets `vhost`/`connections`
  from `SourceConfigFields` -> `OtherSourceConfig`. Tests: `internal/forms/options/options_test.go`,
  `choices_test.go`, `ui/src/__tests__/formBuilderOptionsSource.test.tsx`.
