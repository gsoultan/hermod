// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package http

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/factory"
	"github.com/gsoultan/hermod/internal/storage"
	_ "github.com/gsoultan/hermod/pkg/comm/transformer/features"
	_ "github.com/gsoultan/hermod/pkg/comm/transformer/genai/retrieve"
	_ "github.com/gsoultan/hermod/pkg/infra/pgdriver"
	"github.com/gsoultan/hermod/pkg/infra/state"
)

// importTemplate stores a template as an import of it does, with its AI nodes
// pointed at the stand-in model. change edits a node before it is stored.
func importTemplate(t *testing.T, e *env, file, modelURL string, change func(*storage.WorkflowNode)) storage.Workflow {
	t.Helper()
	raw, err := os.ReadFile("../../../../examples/templates/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var tmpl struct {
		Data storage.WorkflowExportBundle `json:"data"`
	}
	if err := json.Unmarshal(raw, &tmpl); err != nil {
		t.Fatal(err)
	}
	wf := tmpl.Data.Workflow
	wf.VHost = "team-a"
	for i := range wf.Nodes {
		if _, ok := wf.Nodes[i].Config["apiKey"]; ok {
			wf.Nodes[i].Config["provider"] = "openai_compatible"
			wf.Nodes[i].Config["baseUrl"] = modelURL
			wf.Nodes[i].Config["apiKey"] = ""
		}
		if change != nil {
			change(&wf.Nodes[i])
		}
	}
	for _, src := range tmpl.Data.Sources {
		src.VHost = "team-a"
		if err := e.store.CreateSource(t.Context(), src); err != nil {
			t.Fatal(err)
		}
	}
	for _, snk := range tmpl.Data.Sinks {
		snk.VHost = "team-a"
		if err := e.store.CreateSink(t.Context(), snk); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.store.CreateWorkflow(t.Context(), wf); err != nil {
		t.Fatal(err)
	}
	return wf
}

// recordSinks makes every sink of the workflow record what it is sent.
func recordSinks(e *env) *recordingSink {
	sink := &recordingSink{}
	e.reg.SetFactories(nil, func(factory.SinkConfig) (hermod.Sink, error) { return sink, nil })
	return sink
}

// runTemplate sends message through the workflow and fails unless it ends in
// the wanted state. It returns the run as the API answered it.
func runTemplate(t *testing.T, e *env, id, want string, message map[string]any) string {
	t.Helper()
	body, err := json.Marshal(map[string]any{"message": message})
	if err != nil {
		t.Fatal(err)
	}
	rec := e.do(t, http.MethodPost, "/api/workflows/"+id+"/run", string(body), storage.RoleEditor, "team-a")
	var run struct {
		Status string `json:"status"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &run)
	if rec.Code != http.StatusOK || run.Status != want {
		t.Fatalf("run: %d, status %q, want %q: %s", rec.Code, run.Status, want, rec.Body.String())
	}
	return rec.Body.String()
}

// The approver reads what the change does and what could go wrong before the
// raw request, and nothing is carried out until they approve.
func TestApprovalCopilotTemplateRunsEndToEnd(t *testing.T) {
	const brief = "- Drops the orders_old table\n- Cannot be undone without a backup"
	llm, calls := scriptedLLM(t, brief)
	e := newEnv(t)
	wf := importTemplate(t, e, "ai_approval_copilot.json", llm.URL, nil)
	sink := recordSinks(e)

	runTemplate(t, e, wf.ID, "waiting", map[string]any{"title": "Clean up", "sql": "DROP TABLE orders_old"})
	if calls() != 1 || len(sink.received()) != 0 {
		t.Fatalf("%d model calls and %d changes carried out before the decision, want 1 and 0", calls(), len(sink.received()))
	}
	apps, _, err := e.store.ListApprovals(t.Context(), storage.ApprovalFilter{WorkflowID: wf.ID, Status: "pending"})
	if err != nil || len(apps) != 1 {
		t.Fatalf("approvals = %+v, %v", apps, err)
	}
	if got := apps[0].FormDefinition["brief"]; got != brief {
		t.Errorf("brief = %v, want the model's summary", got)
	}
	if apps[0].FormDefinition["fields"] == nil {
		t.Error("the form that asks for a reason was lost")
	}
	if err := e.reg.ResumeApproval(t.Context(), apps[0], "approved"); err != nil {
		t.Fatal(err)
	}
	if sent := sink.received(); len(sent) != 1 || sent[0]["sql"] != "DROP TABLE orders_old" {
		t.Fatalf("carried out = %v, want the one approved change", sent)
	}
}

// A new lead is looked up and scored, and Salesforce gets only the three
// fields the update is for. A lead with no website goes no further.
func TestLeadEnrichmentTemplateRunsEndToEnd(t *testing.T) {
	llm, calls := scriptedLLM(t, `{"company_summary":"Acme runs warehouses.","rating":"Hot","reason":"It runs its own databases."}`)
	company := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("website") != "acme.example" {
			t.Errorf("looked up %q", r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, `{"employees":200}`)
	}))
	t.Cleanup(company.Close)

	e := newEnv(t)
	wf := importTemplate(t, e, "ai_lead_enrichment.json", llm.URL, func(n *storage.WorkflowNode) {
		if n.ID == "company" {
			n.Config["url"], n.Config["token"] = company.URL, "test"
		}
	})
	sink := recordSinks(e)

	lead := func(website string) map[string]any {
		return map[string]any{"operation": "create", "table": "leads", "after": map[string]any{
			"id": 7, "company": "Acme", "website": website, "salesforce_id": "00Q1", "email": "ada@acme.example"}}
	}
	runTemplate(t, e, wf.ID, "completed", lead(""))
	if calls() != 0 || len(sink.received()) != 0 {
		t.Fatalf("a lead with no website reached the model or Salesforce")
	}
	runTemplate(t, e, wf.ID, "completed", lead("acme.example"))
	sent := sink.received()
	if len(sent) != 1 {
		t.Fatalf("updated %d leads, want 1", len(sent))
	}
	got := rowOf(sent[0])
	if got["Id"] != "00Q1" || got["Rating"] != "Hot" || got["Description"] != "Acme runs warehouses. It runs its own databases." {
		t.Errorf("lead update = %v", got)
	}
	if _, ok := got["email"]; ok {
		t.Errorf("the update carries columns Salesforce has no field for: %v", got)
	}
}

// rowOf is the row a sink was sent: the after-image of a change, or the
// message itself.
func rowOf(m map[string]any) map[string]any {
	switch after := m["after"].(type) {
	case map[string]any:
		return after
	case json.RawMessage:
		var row map[string]any
		if json.Unmarshal(after, &row) == nil {
			return row
		}
	}
	return m
}

// Four negative posts in the hour are quiet, the fifth alerts once with its
// translation, and the sixth does not alert again.
func TestSocialListeningTemplateAlertsOnceOnASpike(t *testing.T) {
	negative := `{"label":"negative","confidence":0.9,"reason":"a complaint"}`
	llm, _ := scriptedLLM(t, negative, negative, negative, negative, negative,
		`{"t1":"The app keeps crashing"}`, negative)
	e := newEnv(t)
	wf := importTemplate(t, e, "ai_social_listening.json", llm.URL, nil)
	sink := recordSinks(e)

	for i := range 6 {
		runTemplate(t, e, wf.ID, "completed", map[string]any{"content": "La app se cierra " + strconv.Itoa(i)})
		if want := min(i/4, 1); len(sink.received()) != want {
			t.Fatalf("after post %d: %d alerts, want %d", i+1, len(sink.received()), want)
		}
	}
	got := sink.received()[0]
	if got["text"] != "5 negative posts in the last hour. The latest: The app keeps crashing" {
		t.Errorf("alert = %v", got)
	}
}

// embeddingLLM answers /embeddings with one vector per input, and a question
// with what it was asked, so a test can see what reached the model. The
// vector's first number is the input's length, which tells texts apart.
func embeddingLLM(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/embeddings") {
			asked, _ := io.ReadAll(r.Body)
			_ = json.NewEncoder(w).Encode(map[string]any{"model": "m", "choices": []any{map[string]any{
				"message": map[string]any{"content": string(asked)}, "finish_reason": "stop"}}})
			return
		}
		var req struct {
			Input any `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		inputs, ok := req.Input.([]any)
		if !ok {
			inputs = []any{req.Input}
		}
		data := make([]any, 0, len(inputs))
		for i, in := range inputs {
			vector := make([]float64, 1536)
			text, _ := in.(string)
			vector[0], vector[1] = float64(len(text)), 1
			data = append(data, map[string]any{"index": i, "embedding": vector})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "m", "data": data, "usage": map[string]any{"prompt_tokens": 1}})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// The documents table is followed into a real pgvector table: a document is
// cut into pieces, an edit replaces its old pieces, and a delete removes them.
// It runs the table's SQL as docs/ai-automation.md gives it.
func TestKnowledgeBaseSyncTemplateAgainstPgvector(t *testing.T) {
	dsn := os.Getenv("PGVECTOR_DSN")
	if os.Getenv("HERMOD_INTEGRATION") != "1" || dsn == "" {
		t.Skip("integration: set HERMOD_INTEGRATION=1 and PGVECTOR_DSN to run")
	}
	db := openKnowledgeBase(t, dsn)
	llm := embeddingLLM(t)
	e := newEnv(t)
	wf := importTemplate(t, e, "ai_knowledge_base_sync.json", llm.URL, nil)
	// The two database connections, pointed at the test server.
	src, err := e.store.GetSource(t.Context(), "ai-kb-vectors-query")
	if err != nil {
		t.Fatal(err)
	}
	src.Config = map[string]string{"connection_string": dsn, "use_cdc": "false"}
	if err := e.store.UpdateSource(t.Context(), src); err != nil {
		t.Fatal(err)
	}
	e.reg.SetFactories(nil, func(cfg factory.SinkConfig) (hermod.Sink, error) {
		cfg.Config["connection_string"] = dsn
		return factory.CreateSink(cfg)
	})

	pieces := func() (n, longest int) {
		t.Helper()
		if err := db.QueryRowContext(t.Context(),
			"SELECT count(*), coalesce(max(length(content)), 0) FROM kb_chunks WHERE doc_id = '42'").Scan(&n, &longest); err != nil {
			t.Fatal(err)
		}
		return n, longest
	}
	change := func(op, body string) map[string]any {
		row := map[string]any{"id": 42, "title": "Refunds", "body": body}
		if op == "delete" {
			return map[string]any{"operation": op, "table": "documents", "before": row}
		}
		return map[string]any{"operation": op, "table": "documents", "after": row}
	}

	paragraph := strings.Repeat("Refunds take five days. ", 40) // 960 characters
	runTemplate(t, e, wf.ID, "completed", change("create", paragraph+"\n\n"+paragraph+"\n\n"+paragraph))
	if n, longest := pieces(); n != 3 || longest > 1600 {
		t.Fatalf("a three-paragraph document became %d pieces, the longest %d characters; want 3 of at most 1,600", n, longest)
	}
	runTemplate(t, e, wf.ID, "completed", change("update", "Refunds take two days."))
	if n, _ := pieces(); n != 1 {
		t.Fatalf("after the edit there are %d pieces, want the 1 new one", n)
	}
	// The second template answers from what the first one stored.
	e.reg.SetStateStore(state.NewMemoryStore())
	chat := importTemplate(t, e, "ai_knowledge_base_chat.json", llm.URL, func(n *storage.WorkflowNode) {
		if n.ID == "find" {
			n.Config["connectionString"] = dsn
		}
	})
	answer := runTemplate(t, e, chat.ID, "completed", map[string]any{"message": "How long do refunds take?", "conversation_id": "c-1"})
	_, answer, _ = strings.Cut(answer, `"ai_output"`)
	if !strings.Contains(answer, "Refunds take two days.") || !strings.Contains(answer, "How long do refunds take?") {
		t.Fatalf("the model was not given the question with the stored piece: %s", answer)
	}

	runTemplate(t, e, wf.ID, "completed", change("delete", ""))
	if n, _ := pieces(); n != 0 {
		t.Fatalf("after the delete there are %d pieces, want 0", n)
	}
}

// openKnowledgeBase creates kb_chunks with the SQL the documentation gives.
func openKnowledgeBase(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	doc, err := os.ReadFile("../../../../docs/ai-automation.md")
	if err != nil {
		t.Fatal(err)
	}
	_, ddl, ok := strings.Cut(string(doc), "```sql\nCREATE EXTENSION IF NOT EXISTS vector;")
	ddl, _, closed := strings.Cut(ddl, "```")
	if !ok || !closed {
		t.Fatal("docs/ai-automation.md no longer gives the SQL for kb_chunks")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), "DROP TABLE IF EXISTS kb_chunks")
		_ = db.Close()
	})
	for _, q := range []string{"CREATE EXTENSION IF NOT EXISTS vector", "DROP TABLE IF EXISTS kb_chunks", ddl} {
		if _, err := db.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%v: %s", err, q)
		}
	}
	return db
}
