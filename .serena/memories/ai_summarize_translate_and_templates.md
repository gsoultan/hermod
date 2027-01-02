# Summarize, Translate, the approval brief and the AI templates

- `ai_summarize` and `ai_translate` are `pkg/comm/transformer/genai/summarize.go` and
  `translate.go`; forms `configs/ai/AISummarizeConfig.tsx`, `AITranslateConfig.tsx`. Before, both
  palette entries added an `ai_prompt`; saved nodes of that kind are left as they are.
- **Translate makes one call for all its fields**, with neutral keys (`t1`, `t2`) in a JSON schema,
  so a field's name is never sent or translated. `translatedFields.ts` mirrors the Go naming
  (`after.`/`source.` stripped, then `suffix`) so the next step is offered the new fields.
- Both go through `ask`, so they have the answer cache and an estimate before a preview; Translate shares
  `askForObject` with Extract.
- **An answer that hit the token limit is an error** in both (`cutOff`). It reads like a whole one.
- **A blank text makes no call; a named field the message lacks is an error.** That is a typo.
- Required settings per AI step are in `aiNodeTypes` (`workflow_validation_ai.go`); add a new step there.
- **Approval `brief`** is a template rendered when the approval is created, into
  `FormDefinition["brief"]` (a copy: the node's own form is shared). The Approvals page treats one
  with a brief like one with a form: it must be reviewed, never approved from its row or in bulk.
- **Templates** live in `examples/templates/`. `internal/executions/transport/http/ai_templates_e2e_test.go`
  runs each against a stand-in model, and the knowledge base pair against a real pgvector
  (`PGVECTOR_DSN`), creating `kb_chunks` from the SQL in docs/ai-automation.md, so the two cannot drift.
- **gopher-lua 1.1.1 crashes on `f(x or y) .. z`** (nil dereference in `stringConcat`). Put the
  `or` in a local first. The Lua step also turns an `int64` column into nil (`toLValue`), so the
  sync template makes `doc_id` text before it.
- Salesforce: the id and the external id go in the address, never in the body (`update_test.go`).
