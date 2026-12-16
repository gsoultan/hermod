// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package options

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
	_ "modernc.org/sqlite"
)

func TestParseReplyReadsListsAtAPath(t *testing.T) {
	cases := []struct {
		name string
		body string
		src  Source
		want []Option
	}{
		{"list of text", `["Red","Green","Red"]`, Source{}, []Option{{"Red", "Red"}, {"Green", "Green"}}},
		{"nested objects", `{"data":{"items":[{"id":7,"name":"Jakarta"},{"id":9,"name":"Bandung"}]}}`,
			Source{ItemsPath: "data.items", ValuePath: "id", LabelPath: "name"},
			[]Option{{"7", "Jakarta"}, {"9", "Bandung"}}},
		{"label defaults to value", `[{"code":"ID"},{"code":"SG"}]`, Source{ValuePath: "code"},
			[]Option{{"ID", "ID"}, {"SG", "SG"}}},
		{"deep path and index", `{"rows":[{"c":{"k":"a"}}]}`, Source{ItemsPath: "rows", ValuePath: "c.k"}, []Option{{"a", "a"}}},
		{"big numbers keep their digits", `[{"id":9007199254740993}]`, Source{ValuePath: "id"}, []Option{{"9007199254740993", "9007199254740993"}}},
		{"items with no value are skipped", `[{"id":1},{"x":2},{"id":null}]`, Source{ValuePath: "id"}, []Option{{"1", "1"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := parseReply([]byte(c.body), c.src)
			if err != nil {
				t.Fatal(err)
			}
			if fmt.Sprint(got) != fmt.Sprint(c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestParseReplyNamesWhatIsWrong(t *testing.T) {
	if _, err := parseReply([]byte(`{"a":1}`), Source{}); err == nil || !strings.Contains(err.Error(), "set the path") {
		t.Fatalf("an object with no path should ask for the path, got %v", err)
	}
	if _, err := parseReply([]byte(`{"a":1}`), Source{ItemsPath: "b"}); err == nil || !strings.Contains(err.Error(), `"b"`) {
		t.Fatalf("a missing path should be named, got %v", err)
	}
	if _, err := parseReply([]byte(`<html>`), Source{}); err == nil {
		t.Fatal("HTML is not a list of choices")
	}
}

func TestParseReplyStopsAtTheLimit(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("[")
	for i := range MaxOptions + 50 {
		if i > 0 {
			sb.WriteString(",")
		}
		fmt.Fprintf(&sb, "%d", i)
	}
	sb.WriteString("]")
	got, err := parseReply([]byte(sb.String()), Source{})
	if err != nil || len(got) != MaxOptions {
		t.Fatalf("got %d options, %v; want %d", len(got), err, MaxOptions)
	}
}

// The choices are shown on a public page, so an option API pointed at the
// host itself or at the cloud metadata service would publish what answers
// there. The check runs on the dialled address, after DNS.
func TestOptionAPIsMayNotReachTheHostOrMetadata(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:80", "[::1]:443", "169.254.169.254:80", "0.0.0.0:80", "[fe80::1]:80"} {
		if err := refuseInternal("tcp", addr, nil); err == nil {
			t.Errorf("%s should be refused", addr)
		}
	}
	for _, addr := range []string{"10.1.2.3:8080", "192.168.1.5:80", "8.8.8.8:443"} {
		if err := refuseInternal("tcp", addr, nil); err != nil {
			t.Errorf("%s should be allowed: %v", addr, err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`["x"]`)) }))
	defer srv.Close()
	_, err := fetchAPI(t.Context(), NewClient(), Source{Kind: KindAPI, URL: srv.URL}, nil)
	if err == nil || !strings.Contains(err.Error(), "may not reach") {
		t.Fatalf("a loopback API should be refused by the real client, got %v", err)
	}
}

type fakeSecrets struct{}

func (fakeSecrets) ResolveSecrets(_ context.Context, vhost string, cfg map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range cfg {
		out[k] = strings.ReplaceAll(v, "{{secret.TOKEN}}", "s3cret-"+vhost)
	}
	return out, nil
}

func TestAPISourceSendsResolvedSecretsAndBody(t *testing.T) {
	var gotAuth, gotBody, gotType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotType = r.Header.Get("Authorization"), r.Header.Get("Content-Type")
		b := make([]byte, 100)
		n, _ := r.Body.Read(b)
		gotBody = string(b[:n])
		_, _ = w.Write([]byte(`{"items":[{"v":"a","l":"A"}]}`))
	}))
	defer srv.Close()
	r := &Resolver{Client: srv.Client(), Secrets: fakeSecrets{}}
	got, err := r.Load(t.Context(), "sales", Source{
		Kind: KindAPI, URL: srv.URL, Method: "post", Body: `{"q":1}`,
		Headers:   map[string]string{"Authorization": "Bearer {{secret.TOKEN}}"},
		ItemsPath: "items", ValuePath: "v", LabelPath: "l",
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer s3cret-sales" || gotBody != `{"q":1}` || gotType != "application/json" {
		t.Fatalf("auth %q body %q type %q", gotAuth, gotBody, gotType)
	}
	if len(got) != 1 || got[0] != (Option{"a", "A"}) {
		t.Fatalf("got %v", got)
	}
}

func TestAPISourceReportsAFailedReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer srv.Close()
	_, err := (&Resolver{Client: srv.Client()}).Load(t.Context(), "", Source{Kind: KindAPI, URL: srv.URL})
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("got %v", err)
	}
}

// A token in the address's query must not come back in an error, which the
// builder shows and the log keeps.
func TestAPIErrorsDoNotQuoteTheAddress(t *testing.T) {
	r := &Resolver{Client: &http.Client{Transport: failing{}}}
	_, err := r.Load(t.Context(), "", Source{Kind: KindAPI, URL: "https://api.example.com/list?key=TOPSECRET"})
	if err == nil || strings.Contains(err.Error(), "TOPSECRET") {
		t.Fatalf("got %v", err)
	}
}

type failing struct{}

func (failing) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, &net.OpError{Op: "dial", Err: errors.New("refused")}
}

func TestResolverCachesAndServesStaleChoicesWhenLoadingFails(t *testing.T) {
	var calls atomic.Int32
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		if fail.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`["a","b"]`))
	}))
	defer srv.Close()
	now := time.Unix(1000, 0)
	r := &Resolver{Client: srv.Client(), Now: func() time.Time { return now }}
	src := Source{Kind: KindAPI, URL: srv.URL, CacheSeconds: 60}

	for range 3 {
		if got, err := r.Resolve(t.Context(), "", src); err != nil || len(got) != 2 {
			t.Fatalf("got %v, %v", got, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("fresh choices should come from the cache; API called %d times", calls.Load())
	}

	now = now.Add(2 * time.Minute)
	fail.Store(true)
	if got, err := r.Resolve(t.Context(), "", src); err != nil || len(got) != 2 {
		t.Fatalf("an API that is down should leave the last choices in place: %v, %v", got, err)
	}

	now = now.Add(staleFor)
	if _, err := r.Resolve(t.Context(), "", src); err == nil {
		t.Fatal("choices older than a day should not be served")
	}
}

type fakeDBs struct {
	src storage.Source
	db  *sql.DB
}

func (f fakeDBs) GetSourceConfig(context.Context, string) (storage.Source, error) { return f.src, nil }
func (f fakeDBs) GetOrOpenDBByID(context.Context, string) (*sql.DB, string, error) {
	return f.db, f.src.Type, nil
}

func sqliteDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	for _, q := range []string{
		`CREATE TABLE city (id INTEGER, name TEXT)`,
		`INSERT INTO city VALUES (1,'Jakarta'),(2,'Bandung'),(3,NULL)`,
	} {
		if _, err := db.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestDatabaseSourceReadsLabelsAndValues(t *testing.T) {
	db := sqliteDB(t)
	r := &Resolver{Databases: fakeDBs{src: storage.Source{ID: "s1", Name: "crm", Type: "sqlite", VHost: "sales"}, db: db}}
	got, err := r.Load(t.Context(), "sales", Source{Kind: KindDatabase, SourceID: "s1",
		Query: "SELECT id, name FROM city WHERE name IS NOT NULL ORDER BY id", ValueColumn: "ID", LabelColumn: "name"})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got) != fmt.Sprint([]Option{{"1", "Jakarta"}, {"2", "Bandung"}}) {
		t.Fatalf("got %v", got)
	}
	_, err = r.Load(t.Context(), "sales", Source{Kind: KindDatabase, SourceID: "s1", Query: "SELECT id FROM city", ValueColumn: "code"})
	if err == nil || !strings.Contains(err.Error(), `no column "code"`) {
		t.Fatalf("a missing column should be named, got %v", err)
	}
}

// A form's query runs for every visitor; it must never change data.
func TestDatabaseSourceRefusesQueriesThatWrite(t *testing.T) {
	db := sqliteDB(t)
	r := &Resolver{Databases: fakeDBs{src: storage.Source{ID: "s1", Type: "sqlite"}, db: db}}
	for _, q := range []string{
		"DELETE FROM city",
		"SELECT 1; DELETE FROM city",
		"WITH x AS (DELETE FROM city RETURNING id) SELECT id FROM x",
		"UPDATE city SET name = 'x'",
	} {
		if _, err := r.Load(t.Context(), "", Source{Kind: KindDatabase, SourceID: "s1", Query: q}); err == nil {
			t.Errorf("%q should be refused", q)
		}
	}
	var n int
	if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM city").Scan(&n); err != nil || n != 3 {
		t.Fatalf("the table changed: %d rows, %v", n, err)
	}
}

// A form in one vhost must not read another vhost's connection, nor learn it exists.
func TestDatabaseSourceStaysInTheFormsVHost(t *testing.T) {
	r := &Resolver{Databases: fakeDBs{src: storage.Source{ID: "s1", Type: "sqlite", VHost: "finance"}, db: sqliteDB(t)}}
	_, err := r.Load(t.Context(), "sales", Source{Kind: KindDatabase, SourceID: "s1", Query: "SELECT 1"})
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("got %v", err)
	}
}

func TestValidate(t *testing.T) {
	bad := []Source{
		{Kind: "ftp"},
		{Kind: KindAPI},
		{Kind: KindAPI, URL: "https://x", Method: "DELETE"},
		{Kind: KindDatabase, Query: "SELECT 1"},
		{Kind: KindDatabase, SourceID: "a"},
		{Kind: KindAPI, URL: "https://x", CacheSeconds: -1},
	}
	for _, s := range bad {
		if s.Validate() == nil {
			t.Errorf("%+v should be refused", s)
		}
	}
	if (&Source{Kind: KindStatic}).Validate() != nil || (*Source)(nil).Validate() != nil {
		t.Error("static and missing sources are valid")
	}
}
