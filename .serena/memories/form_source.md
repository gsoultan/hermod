# Form source (internal/forms/transport/http, pkg/comm/source/form)

- Source config is `hermod.StringMap`: the builder saves `fields` as an array and it comes back as
  JSON text. The UI reads it with `formFieldsFromConfig` (ui/src/components/forms/formFields.ts).
  `FormLayoutBuilder` copies its props into state once, so `OtherSourceConfig` mounts it only while open.
- Title/description keys are `form_title`/`form_description` (older forms: `title`/`description`).
- `form.CanonicalPath` is the one spelling of a form path (`/api/forms/<slug>`): the handler, page,
  FormSource, Register/Dispatch all go through it. Compare stored paths only through it.
- Submission pipeline (HandleForm): POST only → find source → rate limit → `readSubmission`
  (MaxBytesReader, `UseNumber`, ≤1000 keys) → honeypot/Turnstile (`BotProtectionCheck` with minMs 0)
  → signed page token for non-JSON posts (token.go, HMAC of source id + issued + nonce, key from
  JWTSecret, else per-process) → `checkAnswers` (per-type rules, drops unknown keys) → `checkUploads`
  → `checkEmailDomains` → extra params → store → `WakeUpWorkflow`.
- Numbers: JSON number unless a float64 would change the digits, then the text (answers.go `number`).
- Uploads are inline base64 `Upload{name,type,size,sha256,data}`; type by `http.DetectContentType`
  plus a markup sniff; SVG/HTML/XML/JS never accepted.
- Form page: CSP `default-src 'none'; script-src 'self'`, frame-ancestors *, no X-Frame-Options;
  Turnstile origin added only when both keys are set. The one script is assets/form.js (go:embed,
  served at /forms/_hermod/form.js): rules, pages, groups, calc, signature, iframe resize.
- Rules (`dependsOn`/`operator`/`value`) are evaluated in rules.go and mirrored in form.js; the
  server drops answers of hidden fields and skips their required check (`hiddenFields` fixpoint).
- Calculated fields: calc.go is a small recursive-descent evaluator (no eval), mirrored in form.js;
  the server recomputes, never trusts the posted value. Groups post `name.N.col` (group.go).
- Style: style.go parses `form_style` through an allow-list into CSS variables; UI side is
  ui/src/components/forms/formStyle.ts. Preview: preview.go, in-memory, auth-only POST.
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
