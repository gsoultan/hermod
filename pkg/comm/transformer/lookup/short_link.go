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
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/transformer"
	"github.com/gsoultan/hermod/pkg/comm/transformer/core"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
	"github.com/gsoultan/hermod/pkg/infra/httpclient"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
	short "github.com/gsoultan/short-sdk/go"
)

func init() {
	transformer.Register("short_link", NewShortLinkTransformer())
}

// ShortLinkTransformer is short_link: it makes a short link for an address in
// the record on a short server, through short-sdk, and writes the short
// address into the record.
//
// Config:
//   - baseUrl, apiKey: the short server and its key. Both resolve for the
//     record's vhost only ({{secret.NAME}}), so row data cannot choose where
//     the key goes. Plain http is refused off loopback.
//   - url: the address to shorten, a template over the record. Required.
//   - alias: the link's ending; empty for a random one.
//   - host: one of the account's own domains; empty for the server's main one.
//   - password: what visitors must enter; empty for none.
//   - expiresInDays: when the link stops working; empty for never.
//   - targetField: where the short address goes, default "short_url".
//   - onLinkError: "fail" (default), or "original" to pass the long address on in
//     targetField when no link could be made. A wrong setting or key always
//     fails, and a busy server is waited for. Not onError, which is the node's own error
//     handling.
//   - timeout: how long one link may take, tries included, default 10s.
//
// A record makes one link however often it is delivered: the request id sent
// with it is derived from the message, and the server answers a repeated one
// with the link it made before.
type ShortLinkTransformer struct {
	mu      sync.Mutex
	clients map[string]*shortClient
}

// NewShortLinkTransformer builds the transformer with an empty client cache.
func NewShortLinkTransformer() *ShortLinkTransformer {
	return &ShortLinkTransformer{clients: map[string]*shortClient{}}
}

const (
	defaultShortLinkField   = "short_url"
	defaultShortLinkTimeout = 10 * time.Second
	shortLinkMaxTimeout     = 2 * time.Minute
	shortLinkMaxDays        = 3650

	// shortLinkMaxClients bounds the client cache; a rotated key mints a new
	// client, so the old ones are dropped.
	shortLinkMaxClients = 32

	// shortLinkCheckTTL is how long a preview trusts a key it has checked. A
	// dry run is a preview of every record.
	shortLinkCheckTTL = time.Minute

	shortLinkOnErrorFail     = "fail"
	shortLinkOnErrorOriginal = "original"
)

// shortClient is one SDK client, shared by the records of every node that uses
// the same server and key.
type shortClient struct {
	*short.Client

	mu      sync.Mutex
	checked time.Time
}

// check asks the server for something harmless, to find a wrong address or key
// without making a link.
func (c *shortClient) check(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.checked) < shortLinkCheckTTL {
		return nil
	}
	if _, err := c.List(ctx, short.ListOptions{Limit: 1}); err != nil {
		return err
	}
	c.checked = time.Now()
	return nil
}

// shortLinkRequest is a node's config, resolved for one record.
type shortLinkRequest struct {
	baseURL, apiKey string
	link            short.NewLink
	days            int
	targetField     string
	onError         string
	timeout         time.Duration
}

// shortLinkPermanent marks a problem that another try of the same record meets
// again, so it goes to the dead-letter path at once.
func shortLinkPermanent(format string, args ...any) error {
	return fmt.Errorf("short_link: "+format+": %w", append(args, hermod.ErrPermanent)...)
}

func resolveShortLinkRequest(config map[string]any, msg hermod.Message) (shortLinkRequest, error) {
	setting := func(key string) string { return strings.TrimSpace(core.GetConfigString(config, key)) }
	req := shortLinkRequest{
		baseURL:     strings.TrimSpace(evaluator.ResolveTemplateScoped(setting("baseUrl"), msg)),
		apiKey:      strings.TrimSpace(evaluator.ResolveTemplateScoped(setting("apiKey"), msg)),
		targetField: setting("targetField"),
		onError:     strings.ToLower(setting("onLinkError")),
		timeout:     defaultShortLinkTimeout,
	}
	if req.targetField == "" {
		req.targetField = defaultShortLinkField
	}
	if err := checkShortServer(req.baseURL); err != nil {
		return req, err
	}
	if req.apiKey == "" {
		return req, shortLinkPermanent("the short server's API key is empty: name the secret that holds it")
	}
	if err := req.readOptions(config); err != nil {
		return req, err
	}
	if setting("url") == "" {
		return req, shortLinkPermanent("choose the address to shorten")
	}
	return req, req.readLink(setting, msg)
}

// checkShortServer keeps the key off the wire in the clear. The address is not
// repeated in an error, since it may hold a credential.
func checkShortServer(raw string) error {
	if raw == "" {
		return shortLinkPermanent("enter the short server's address")
	}
	u, err := url.Parse(raw)
	switch {
	case err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http"):
		return shortLinkPermanent("the short server's address is not a URL like https://sho.rt")
	case u.User != nil || u.RawQuery != "" || u.Fragment != "":
		return shortLinkPermanent("the short server's address holds more than an address; the key has its own setting")
	case u.Scheme == "http" && !isLoopbackHost(u.Hostname()):
		return shortLinkPermanent("refusing plain http to %q: the API key travels in a header, so use https", u.Hostname())
	}
	return nil
}

// readOptions reads the expiry, the timeout and what a failure does.
func (req *shortLinkRequest) readOptions(config map[string]any) error {
	// The editor saves a number, an import may hold text.
	if s := strings.TrimSpace(fmt.Sprint(valueOr(config["expiresInDays"], ""))); s != "" {
		days, err := strconv.Atoi(s)
		if err != nil || days < 1 || days > shortLinkMaxDays {
			return shortLinkPermanent("expires after %q is not a number of days from 1 to %d", s, shortLinkMaxDays)
		}
		req.days = days
	}
	if s := strings.TrimSpace(core.GetConfigString(config, "timeout")); s != "" {
		d, err := time.ParseDuration(s)
		if err != nil || d <= 0 || d > shortLinkMaxTimeout {
			return shortLinkPermanent("timeout %q is not a duration such as %q, at most %s", s, "10s", shortLinkMaxTimeout)
		}
		req.timeout = d
	}
	switch req.onError {
	case "":
		req.onError = shortLinkOnErrorFail
	case shortLinkOnErrorFail, shortLinkOnErrorOriginal:
	default:
		return shortLinkPermanent("when no link can be made is %q or %q, not %q",
			shortLinkOnErrorFail, shortLinkOnErrorOriginal, req.onError)
	}
	return nil
}

// readLink fills in the link from the record. A token with no value is refused
// rather than sent as a hole: the link would lead to the wrong place, or have
// no password. Only an alias or domain that is empty altogether is left to the
// server.
func (req *shortLinkRequest) readLink(setting func(string) string, msg hermod.Message) error {
	value := map[string]string{}
	for _, key := range []string{"url", "alias", "host", "password"} {
		temp := setting(key)
		value[key] = strings.TrimSpace(evaluator.ResolveTemplateMsg(temp, msg))
		if value[key] == "" && (key == "alias" || key == "host") {
			continue
		}
		if empty := evaluator.EmptyTokens(msg, temp); len(empty) > 0 {
			return shortLinkPermanent("the record has no value for %s, which the link's %s needs", strings.Join(empty, ", "), key)
		}
	}
	if value["url"] == "" {
		return shortLinkPermanent("the address to shorten is empty")
	}
	req.link = short.NewLink{URL: value["url"], Alias: value["alias"], Host: value["host"], Password: value["password"]}
	if req.days > 0 {
		req.link.ExpiresAt = time.Now().AddDate(0, 0, req.days)
	}
	req.link.RequestID = req.requestID(msg)
	return nil
}

// requestID names the link this message asks for, so that the server makes it
// once. What was asked for is part of it, because a polled row keeps its
// message id when it changes, and so is the item's place, because Explode and
// Foreach give every item its message's id. A message without an id gets none,
// and the SDK then makes one for its own tries.
func (req *shortLinkRequest) requestID(msg hermod.Message) string {
	if msg.ID() == "" {
		return ""
	}
	h := sha256.New()
	for _, part := range []string{
		msg.ID(), msg.Metadata()["_fanout_index"],
		req.link.URL, req.link.Alias, req.link.Host, req.link.Password, strconv.Itoa(req.days),
	} {
		_, _ = fmt.Fprintf(h, "%d:%s", len(part), part)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// previewURL stands in for the short address in a preview.
func (req *shortLinkRequest) previewURL() string {
	base, code := strings.TrimRight(req.baseURL, "/"), req.link.Alias
	if req.link.Host != "" {
		base = "https://" + req.link.Host
	}
	if code == "" {
		code = "preview"
	}
	return base + "/" + code
}

// clientFor is the shared client for the request's server and key. The key is
// only ever inside the digest.
func (t *ShortLinkTransformer) clientFor(req shortLinkRequest) (*shortClient, error) {
	sum := sha256.Sum256([]byte(req.baseURL + "\x00" + req.apiKey))
	key := hex.EncodeToString(sum[:])

	t.mu.Lock()
	defer t.mu.Unlock()
	if c, ok := t.clients[key]; ok {
		return c, nil
	}
	sdk, err := short.New(req.baseURL, req.apiKey, short.WithHTTPClient(httpclient.DataClient))
	if err != nil {
		return nil, shortLinkPermanent("%w", err)
	}
	if len(t.clients) >= shortLinkMaxClients {
		clear(t.clients)
	}
	c := &shortClient{Client: sdk}
	t.clients[key] = c
	return c, nil
}

// Transform implements transformer.Transformer.
func (t *ShortLinkTransformer) Transform(ctx context.Context, msg hermod.Message, config map[string]any) (hermod.Message, error) {
	if msg == nil {
		return nil, nil
	}
	req, err := resolveShortLinkRequest(config, msg)
	if err != nil {
		return msg, err
	}
	client, err := t.clientFor(req)
	if err != nil {
		return msg, err
	}

	address, err := req.shorten(ctx, client)
	if err != nil {
		if ctx.Err() != nil {
			// A cancelled record is not a failed link.
			return msg, ctx.Err()
		}
		if req.onError != shortLinkOnErrorOriginal || !shortLinkMayFallBack(err) {
			return msg, shortLinkError(err)
		}
		address = req.link.URL
	}
	msg.SetData(req.targetField, address)
	return msg, nil
}

// shorten makes the link and returns its short address. A preview only checks
// the server and the key: a link would stay in the account and use up the
// alias.
func (req *shortLinkRequest) shorten(ctx context.Context, client *shortClient) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, req.timeout)
	defer cancel()
	if sqlutil.Sandboxed(ctx) {
		return req.previewURL(), client.check(ctx)
	}
	link, err := client.Shorten(ctx, req.link)
	if err != nil {
		return "", err
	}
	if link.ShortURL == "" {
		return "", errors.New("short: the answer holds no short address")
	}
	return link.ShortURL, nil
}

func shortLinkBusy(e *short.Error) bool {
	return e.Status == http.StatusTooManyRequests || e.Status == http.StatusServiceUnavailable
}

// shortLinkMayFallBack reports whether the long address may stand in for the
// link. Not for a refused key, which would go unnoticed for every record, nor
// for a busy server, which is worth the wait.
func shortLinkMayFallBack(err error) bool {
	e, ok := errors.AsType[*short.Error](err)
	return !ok || (!shortLinkBusy(e) && e.Status != http.StatusUnauthorized && e.Status != http.StatusForbidden)
}

// shortLinkError says why no link was made: busy when the server has no room,
// permanent when it refused the link or the key, and otherwise left to the
// node's retry policy.
func shortLinkError(err error) error {
	e, ok := errors.AsType[*short.Error](err)
	if !ok {
		return fmt.Errorf("short_link: the short server did not answer: %w", err)
	}
	parts := []string{e.Message}
	for _, field := range slices.Sorted(maps.Keys(e.Fields)) {
		parts = append(parts, field+": "+e.Fields[field])
	}
	said := fmt.Sprintf("%s (HTTP %d)", cutText(strings.Join(parts, "; ")), e.Status)
	switch {
	case shortLinkBusy(e):
		return &hermod.Busy{Err: fmt.Errorf("short_link: the short server is busy: %s", said)}
	case e.Status < 500 && e.Status != http.StatusRequestTimeout:
		return shortLinkPermanent("the short server refused: %s", said)
	}
	return fmt.Errorf("short_link: the short server failed: %s", said)
}
