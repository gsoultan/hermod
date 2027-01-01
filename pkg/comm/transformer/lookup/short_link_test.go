// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package lookup

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/comm/transformer"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// fakeShort answers the links routes of a short server. Like the real one it
// returns the link it made before for a request_id it has seen.
type fakeShort struct {
	srv *httptest.Server

	mu    sync.Mutex
	made  []map[string]any
	byID  map[string]string
	lists int
	auth  string

	status int // what POST answers; 0 makes the link
	reply  string
}

func newFakeShort(t *testing.T) *fakeShort {
	t.Helper()
	f := &fakeShort{byID: map[string]string{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.auth = r.Header.Get("Authorization")
		if f.auth != "Bearer sk_1" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"unauthorized","message":"This key is wrong or was turned off."}}`))
			return
		}
		if r.URL.Path != "/api/v1/links" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		if r.Method == http.MethodGet {
			f.lists++
			_, _ = w.Write([]byte(`{"links":[],"next":""}`))
			return
		}
		if f.status != 0 {
			w.WriteHeader(f.status)
			_, _ = w.Write([]byte(f.reply))
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		id, _ := body["request_id"].(string)
		code, seen := f.byID[id]
		if !seen {
			f.made = append(f.made, body)
			code = "c" + string(rune('0'+len(f.made)))
			f.byID[id] = code
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "code": code, "short_url": "https://sho.rt/" + code})
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeShort) config(extra map[string]any) map[string]any {
	cfg := map[string]any{"baseUrl": f.srv.URL, "apiKey": "sk_1", "url": "{{.link}}"}
	maps.Copy(cfg, extra)
	return cfg
}

func shortMsg(t *testing.T, id string, fields map[string]any) *message.DefaultMessage {
	t.Helper()
	msg := message.AcquireMessage()
	t.Cleanup(msg.Release)
	msg.SetID(id)
	for k, v := range fields {
		msg.SetData(k, v)
	}
	return msg
}

const longURL = "https://example.com/invoices/42?token=abc"

func shorten(t *testing.T, msg hermod.Message, cfg map[string]any) (hermod.Message, error) {
	t.Helper()
	return NewShortLinkTransformer().Transform(t.Context(), msg, cfg)
}

func TestShortLinkIsRegistered(t *testing.T) {
	if _, ok := transformer.Get("short_link"); !ok {
		t.Fatal("short_link is not registered")
	}
}

func TestShortLinkWritesTheShortURLNextToTheLongOne(t *testing.T) {
	f := newFakeShort(t)
	out, err := shorten(t, shortMsg(t, "m1", map[string]any{"link": longURL}), f.config(nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := out.Data()["short_url"]; got != "https://sho.rt/c1" {
		t.Errorf("short_url = %v", got)
	}
	if got := out.Data()["link"]; got != longURL {
		t.Errorf("link = %v, want it unchanged", got)
	}
	if f.made[0]["url"] != longURL {
		t.Errorf("sent %v", f.made[0])
	}
}

func TestShortLinkSendsEverySetting(t *testing.T) {
	f := newFakeShort(t)
	before := time.Now()
	out, err := shorten(t, shortMsg(t, "m1", map[string]any{"link": longURL, "no": 42, "pin": "s3cret"}), f.config(map[string]any{
		"alias": "inv-{{.no}}", "host": "go.example.com", "password": "{{.pin}}",
		// The editor's NumberInput saves a number.
		"expiresInDays": float64(7), "targetField": "links.pay",
	}))
	if err != nil {
		t.Fatal(err)
	}
	sent := f.made[0]
	if sent["alias"] != "inv-42" || sent["host"] != "go.example.com" || sent["password"] != "s3cret" {
		t.Errorf("sent %v", sent)
	}
	at, _ := sent["expires_at"].(float64)
	if want := before.AddDate(0, 0, 7).Unix(); int64(at) < want || int64(at) > want+60 {
		t.Errorf("expires_at = %v, want about %d", sent["expires_at"], want)
	}
	if got := evaluator.GetMsgValByPath(out, "links.pay"); got != "https://sho.rt/c1" {
		t.Errorf("links.pay = %v", got)
	}
}

// A message is delivered at least once. Without a request id of its own, every
// redelivery, node retry and dead-letter replay would make one more link.
func TestShortLinkMakesOneLinkPerMessageHoweverOftenItIsDelivered(t *testing.T) {
	f := newFakeShort(t)
	deliver := func(id, link string) any {
		out, err := shorten(t, shortMsg(t, id, map[string]any{"link": link}), f.config(nil))
		if err != nil {
			t.Fatal(err)
		}
		return out.Data()["short_url"]
	}
	first := deliver("m1", longURL)
	if again := deliver("m1", longURL); again != first || len(f.made) != 1 {
		t.Errorf("a redelivery got %v after %v, %d links made", again, first, len(f.made))
	}
	if other := deliver("m2", longURL); other == first {
		t.Error("another message got the first one's link")
	}
	// A polled row keeps its id when it changes.
	if moved := deliver("m1", "https://example.com/other"); moved == first {
		t.Error("the same message with a new address got the old address's link")
	}
	for id := range f.byID {
		if len(id) == 0 || len(id) > 64 {
			t.Errorf("request_id %q is not 1 to 64 characters", id)
		}
	}
}

// Explode and Foreach give every item its message's id.
func TestShortLinkMakesALinkPerFannedOutItem(t *testing.T) {
	f := newFakeShort(t)
	for _, i := range []string{"0", "1"} {
		msg := shortMsg(t, "m1", map[string]any{"link": longURL})
		msg.SetMetadata("_fanout_index", i)
		if _, err := shorten(t, msg, f.config(nil)); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.made) != 2 {
		t.Errorf("%d links made for 2 items", len(f.made))
	}
}

func TestShortLinkMakesALinkForEachMessageWithoutAnID(t *testing.T) {
	f := newFakeShort(t)
	for range 2 {
		if _, err := shorten(t, shortMsg(t, "", map[string]any{"link": longURL}), f.config(nil)); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.made) != 2 {
		t.Errorf("%d links made for 2 messages", len(f.made))
	}
}

func TestShortLinkRefusesARecordItWouldMakeAWrongLinkFor(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg  map[string]any
		want string
	}{
		"no address":                 {map[string]any{"url": "{{.gone}}"}, "{{.gone}}"},
		"a hole in the address":      {map[string]any{"url": "https://x.test/{{.gone}}"}, "{{.gone}}"},
		"a hole in the alias":        {map[string]any{"alias": "inv-{{.gone}}"}, "{{.gone}}"},
		"a password that is missing": {map[string]any{"password": "{{.gone}}"}, "{{.gone}}"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeShort(t)
			_, err := shorten(t, shortMsg(t, "m1", map[string]any{"link": longURL}), f.config(tc.cfg))
			if !errors.Is(err, hermod.ErrPermanent) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want a permanent one naming %s", err, tc.want)
			}
			if len(f.made) != 0 {
				t.Errorf("made %v", f.made)
			}
		})
	}
}

func TestShortLinkLeavesAnEmptyAliasToTheServer(t *testing.T) {
	f := newFakeShort(t)
	if _, err := shorten(t, shortMsg(t, "m1", map[string]any{"link": longURL}), f.config(map[string]any{"alias": "{{.slug}}"})); err != nil {
		t.Fatal(err)
	}
	if _, set := f.made[0]["alias"]; set {
		t.Errorf("sent alias %v", f.made[0]["alias"])
	}
}

func TestShortLinkRefusesSettingsItCannotUse(t *testing.T) {
	for name, cfg := range map[string]map[string]any{
		"no server":               {"baseUrl": ""},
		"no key":                  {"apiKey": ""},
		"no address":              {"url": " "},
		"http off this machine":   {"baseUrl": "http://sho.rt"},
		"a password in the url":   {"baseUrl": "https://u:hunter2@sho.rt"},
		"a query in the url":      {"baseUrl": "https://sho.rt?key=hunter2"},
		"a server from the row":   {"baseUrl": "{{.link}}"},
		"a key from the row":      {"apiKey": "{{.link}}"},
		"negative days":           {"expiresInDays": float64(-1)},
		"days that are no number": {"expiresInDays": "soon"},
		"a bad timeout":           {"timeout": "soon"},
		"a long timeout":          {"timeout": "1h"},
		"an unknown onLinkError":  {"onLinkError": "skip"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeShort(t)
			_, err := shorten(t, shortMsg(t, "m1", map[string]any{"link": longURL}), f.config(cfg))
			if !errors.Is(err, hermod.ErrPermanent) {
				t.Fatalf("err = %v, want a permanent one", err)
			}
			if strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "sk_1") {
				t.Errorf("the error holds a credential: %v", err)
			}
			if len(f.made) != 0 {
				t.Errorf("made %v", f.made)
			}
		})
	}
}

func TestShortLinkReadsItsKeyFromTheVHostsSecrets(t *testing.T) {
	t.Cleanup(func() { evaluator.SetSecretSource(nil) })
	evaluator.SetSecretSource(panmailScopedSecrets{"tenant-a/SHORT_KEY": "sk_1", "tenant-a/PIN": "s3cret"})
	f := newFakeShort(t)
	msg := shortMsg(t, "m1", map[string]any{"link": longURL})
	msg.SetVHost("tenant-a")
	if _, err := shorten(t, msg, f.config(map[string]any{"apiKey": "{{secret.SHORT_KEY}}", "password": "{{secret.PIN}}"})); err != nil {
		t.Fatal(err)
	}
	if f.made[0]["password"] != "s3cret" {
		t.Errorf("password = %v", f.made[0]["password"])
	}
}

func TestShortLinkSaysWhyTheServerRefused(t *testing.T) {
	f := newFakeShort(t)
	f.status, f.reply = http.StatusConflict, `{"error":{"code":"conflict","message":"Some fields need a change.","fields":{"alias":"That ending is taken."}}}`
	_, err := shorten(t, shortMsg(t, "m1", map[string]any{"link": longURL}), f.config(map[string]any{"alias": "launch"}))
	if !errors.Is(err, hermod.ErrPermanent) {
		t.Errorf("err = %v, want permanent: asking again gets the same answer", err)
	}
	if err == nil || !strings.Contains(err.Error(), "alias: That ending is taken.") {
		t.Errorf("err = %v, want the field's problem", err)
	}
}

func TestShortLinkAsksTheEngineToWaitWhenTheServerIsBusy(t *testing.T) {
	f := newFakeShort(t)
	f.status, f.reply = http.StatusTooManyRequests, `{"error":{"code":"rate_limited","message":"Too many calls."}}`
	// A short timeout ends the SDK's own tries; the last answer still decides.
	_, err := shorten(t, shortMsg(t, "m1", map[string]any{"link": longURL}), f.config(map[string]any{"timeout": "50ms", "onLinkError": "original"}))
	if !errors.Is(err, hermod.ErrBusy) || errors.Is(err, hermod.ErrPermanent) {
		t.Errorf("err = %v, want busy", err)
	}
}

func TestShortLinkCanPassTheLongURLOnInstead(t *testing.T) {
	f := newFakeShort(t)
	f.status, f.reply = http.StatusUnprocessableEntity, `{"error":{"code":"invalid","message":"no"}}`
	cfg := f.config(map[string]any{"onLinkError": "original"})
	out, err := shorten(t, shortMsg(t, "m1", map[string]any{"link": longURL}), cfg)
	if err != nil || out.Data()["short_url"] != longURL {
		t.Errorf("refused: %v, %v", out, err)
	}

	f.srv.Close()
	cfg["timeout"] = "50ms"
	out, err = shorten(t, shortMsg(t, "m1", map[string]any{"link": longURL}), cfg)
	if err != nil || out.Data()["short_url"] != longURL {
		t.Errorf("unreachable: %v, %v", out, err)
	}
}

// A wrong key is a setting, not a bad moment: falling back would send long
// links for as long as nobody looks.
func TestShortLinkFailsOnAWrongKeyWhateverTheFallbackSays(t *testing.T) {
	f := newFakeShort(t)
	_, err := shorten(t, shortMsg(t, "m1", map[string]any{"link": longURL}), f.config(map[string]any{"apiKey": "sk_2", "onLinkError": "original"}))
	if !errors.Is(err, hermod.ErrPermanent) || strings.Contains(err.Error(), "sk_2") {
		t.Errorf("err = %v", err)
	}
}

func TestShortLinkReportsACancelledRecordAsCancelled(t *testing.T) {
	f := newFakeShort(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := NewShortLinkTransformer().Transform(ctx, shortMsg(t, "m1", map[string]any{"link": longURL}), f.config(map[string]any{"onLinkError": "original"}))
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func preview(t *testing.T) context.Context {
	t.Helper()
	sb := sqlutil.NewSandbox(t.Context())
	t.Cleanup(func() { _ = sb.Rollback() })
	return sqlutil.WithSandbox(t.Context(), sb)
}

// A preview checks the server and key with a read, and makes no link: it would
// stay in the account and use up the alias.
func TestShortLinkMakesNoLinkInAPreview(t *testing.T) {
	f := newFakeShort(t)
	tr, ctx := NewShortLinkTransformer(), preview(t)
	for range 3 {
		out, err := tr.Transform(ctx, shortMsg(t, "m1", map[string]any{"link": longURL}), f.config(map[string]any{"alias": "launch"}))
		if err != nil {
			t.Fatal(err)
		}
		if got := out.Data()["short_url"]; got != f.srv.URL+"/launch" {
			t.Errorf("short_url = %v", got)
		}
	}
	if len(f.made) != 0 {
		t.Errorf("a preview made %v", f.made)
	}
	// A dry run is a preview of every record.
	if f.lists != 1 {
		t.Errorf("the key was checked %d times, want once", f.lists)
	}

	out, err := tr.Transform(ctx, shortMsg(t, "m1", map[string]any{"link": longURL}), f.config(map[string]any{"host": "go.example.com"}))
	if err != nil || out.Data()["short_url"] != "https://go.example.com/preview" {
		t.Errorf("own domain: %v, %v", out, err)
	}
}

func TestShortLinkPreviewFindsAWrongKey(t *testing.T) {
	f := newFakeShort(t)
	_, err := NewShortLinkTransformer().Transform(preview(t), shortMsg(t, "m1", map[string]any{"link": longURL}), f.config(map[string]any{"apiKey": "sk_2"}))
	if err == nil || !strings.Contains(err.Error(), "turned off") {
		t.Errorf("err = %v, want the server's reason", err)
	}
}

// onError belongs to the node's own error handling, which the editor shows
// under every step. Reading it here would make "Continue" a broken setting and
// every record would go on without a link.
func TestShortLinkLeavesTheNodesOnErrorToTheEngine(t *testing.T) {
	f := newFakeShort(t)
	for _, v := range []string{"fail", "continue", "drop"} {
		out, err := shorten(t, shortMsg(t, v, map[string]any{"link": longURL}), f.config(map[string]any{"onError": v}))
		if err != nil || out.Data()["short_url"] == nil {
			t.Errorf("onError %q: %v", v, err)
		}
	}
}
