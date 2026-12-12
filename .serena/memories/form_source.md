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
- Form page: CSP `default-src 'none'`, Turnstile origin added only when both keys are set.
- Live coverage: ui/__tests__/coverage/forms_e2e.spec.ts (FM1–FM3). The public page is on the API
  port (Vite does not proxy /forms/).
