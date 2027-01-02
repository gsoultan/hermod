// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package browser drives a headless Chrome for workflow steps that work a
// website the way a person does.
//
// Each run gets a browser profile of its own that is thrown away afterwards,
// and reaches only the websites it was opened for: every request of every
// page, frame, worker and pop-up is held until it is checked against that
// list. The browser is Chrome started by Hermod, or one already running
// elsewhere; see Launcher.
package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/gsoultan/hermod/pkg/browser/cdp"
)

// The size of the page a run sees, and of its screenshots.
const (
	viewWidth  = 1280
	viewHeight = 800
)

// Options are one run's limits.
type Options struct {
	// Hosts is what the run may reach. Required.
	Hosts Hosts
	// NoSockets turns WebSockets off. A held write (HoldWrites) sees requests
	// only, and a page can send a form over a socket just as well.
	NoSockets bool
}

// Blocked is a request the run was not allowed to make.
type Blocked struct {
	Method string
	// URL has no query: that is where a page puts tokens.
	URL string
	// Held is set when it was refused as a write (HoldWrites) and not for
	// where it was going.
	Held bool
	// Page is set when it would have replaced the page being shown.
	Page bool
}

// Session is one run: one page in a profile of its own.
type Session struct {
	launcher *Launcher
	conn     *cdp.Conn
	stop     func()
	opts     Options
	script   string

	contextID string
	target    string // the page's target, which is also its main frame's id
	page      string // the page's session
	// Waited is how long the run stood in line for a browser.
	Waited time.Duration

	mu       sync.Mutex
	ready    chan struct{} // closed once the page is attached and guarded
	hold     bool
	sent     int // requests that change something and were let through
	blocked  []Blocked
	inflight map[string]struct{}
	loading  bool
	changed  time.Time // the last time inflight or loading moved
	dialogs  []string
	accept   bool

	closeOnce sync.Once
}

// Open starts a run. It waits for a free browser until ctx ends. The caller
// must Close the session.
func (l *Launcher) Open(ctx context.Context, opts Options) (*Session, error) {
	if len(opts.Hosts) == 0 {
		return nil, errors.New("no websites are allowed")
	}
	waited, err := l.acquire(ctx)
	if err != nil {
		return nil, err
	}
	ep, err := l.endpoint(ctx, opts.Hosts)
	if err != nil {
		l.release()
		return nil, err
	}
	s := &Session{
		launcher: l, stop: ep.stop, opts: opts, script: guardScript(opts), Waited: waited,
		ready: make(chan struct{}), inflight: map[string]struct{}{}, changed: time.Now(),
	}
	if s.conn, err = cdp.Dial(ctx, ep.ws, ep.host, s.event); err != nil {
		ep.stop()
		l.release()
		return nil, err
	}
	if err := s.begin(ctx); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

type object = map[string]any

func (s *Session) begin(ctx context.Context) error {
	var created struct {
		ID string `json:"browserContextId"`
	}
	if err := s.conn.Call(ctx, "", "Target.createBrowserContext", object{"disposeOnDetach": true}, &created); err != nil {
		return err
	}
	s.mu.Lock()
	s.contextID = created.ID
	s.mu.Unlock()
	// From here every new target is paused before its first request, and
	// attached guards it before letting it run.
	if err := s.conn.Call(ctx, "", "Target.setAutoAttach", autoAttach, nil); err != nil {
		return err
	}
	var target struct {
		ID string `json:"targetId"`
	}
	if err := s.conn.Call(ctx, "", "Target.createTarget", object{
		"url": "about:blank", "browserContextId": created.ID, "width": viewWidth, "height": viewHeight,
	}, &target); err != nil {
		return err
	}
	select {
	case <-s.ready:
	case <-ctx.Done():
		return ctx.Err()
	case <-s.conn.Done():
		return cdp.ErrClosed
	}
	// A download has nowhere to go that the workflow could read it from.
	_ = s.conn.Call(ctx, "", "Browser.setDownloadBehavior", object{"behavior": "deny", "browserContextId": created.ID}, nil)
	return s.conn.Call(ctx, s.page, "Emulation.setDeviceMetricsOverride", object{
		"width": viewWidth, "height": viewHeight, "deviceScaleFactor": 1, "mobile": false,
	}, nil)
}

var autoAttach = object{"autoAttach": true, "waitForDebuggerOnStart": true, "flatten": true}

// Close ends the run and everything it opened. It may be called more than
// once.
func (s *Session) Close() {
	s.closeOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
		defer cancel()
		if s.contextID != "" {
			_ = s.conn.Call(ctx, "", "Target.disposeBrowserContext", object{"browserContextId": s.contextID}, nil)
		}
		if s.launcher.url == "" {
			_ = s.conn.Call(ctx, "", "Browser.close", nil, nil)
		}
		_ = s.conn.Close()
		s.stop()
		s.launcher.release()
	})
}

// HoldWrites refuses, while on, every request that could change something: any
// method other than GET, HEAD and OPTIONS. The page stays as it is, and the
// request is reported by TakeBlocked.
func (s *Session) HoldWrites(on bool) {
	s.mu.Lock()
	s.hold = on
	s.mu.Unlock()
}

// Sent is how many requests that send data (a POST, say) the run has made.
func (s *Session) Sent() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sent
}

// AcceptDialogs says how a page's own "Are you sure?" is answered: OK when
// on, Cancel otherwise.
func (s *Session) AcceptDialogs(on bool) {
	s.mu.Lock()
	s.accept = on
	s.mu.Unlock()
}

// TakeBlocked returns the requests refused since it was last called.
func (s *Session) TakeBlocked() []Blocked {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.blocked
	s.blocked = nil
	return out
}

// TakeDialogs returns the messages pages have shown since it was last called.
func (s *Session) TakeDialogs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.dialogs
	s.dialogs = nil
	return out
}

// event runs on the connection's read loop, so it only ever sends.
func (s *Session) event(c *cdp.Conn, ev cdp.Event) {
	switch ev.Method {
	case "Target.attachedToTarget":
		s.attached(c, ev)
	case "Fetch.requestPaused":
		s.paused(c, ev)
	case "Page.javascriptDialogOpening":
		s.dialog(c, ev)
	case "Network.requestWillBeSent", "Network.loadingFinished", "Network.loadingFailed",
		"Page.frameStartedLoading", "Page.frameStoppedLoading":
		s.activity(ev)
	}
}

type targetInfo struct {
	ID        string `json:"targetId"`
	Type      string `json:"type"`
	ContextID string `json:"browserContextId"`
}

// attached puts the guard on a new target and then lets it run.
func (s *Session) attached(c *cdp.Conn, ev cdp.Event) {
	var p struct {
		SessionID string     `json:"sessionId"`
		Info      targetInfo `json:"targetInfo"`
	}
	if json.Unmarshal(ev.Params, &p) != nil {
		return
	}
	s.mu.Lock()
	ours := p.Info.ContextID == s.contextID
	first := ours && p.Info.Type == "page" && s.target == ""
	if first {
		s.target, s.page = p.Info.ID, p.SessionID
	}
	s.mu.Unlock()

	if !ours {
		// Another run's target in a browser both share, or the browser's own.
		_ = c.Send(p.SessionID, "Runtime.runIfWaitingForDebugger", nil)
		_ = c.Send("", "Target.detachFromTarget", object{"sessionId": p.SessionID})
		return
	}
	if p.Info.Type == "page" && !first {
		// A pop-up. The guard script opens links meant for a new window in
		// this one, so what still gets here has nothing the run can see.
		_ = c.Send("", "Target.closeTarget", object{"targetId": p.Info.ID})
		return
	}
	s.guard(c, p.SessionID, p.Info.Type)
	if first {
		close(s.ready)
	}
}

// guard is sent in order and answered in order, so the target is behind it
// before the last message lets it run.
func (s *Session) guard(c *cdp.Conn, session, kind string) {
	_ = c.Send(session, "Fetch.enable", object{"patterns": []object{{"urlPattern": "*"}}})
	_ = c.Send(session, "Network.enable", nil)
	// A service worker answers for the page out of sight of Fetch.
	_ = c.Send(session, "Network.setBypassServiceWorker", object{"bypass": true})
	_ = c.Send(session, "Target.setAutoAttach", autoAttach)
	if kind == "page" || kind == "iframe" {
		_ = c.Send(session, "Page.enable", nil)
		_ = c.Send(session, "Page.addScriptToEvaluateOnNewDocument", object{"source": s.script, "runImmediately": true})
	} else {
		_ = c.Send(session, "Runtime.evaluate", object{"expression": s.script})
	}
	_ = c.Send(session, "Runtime.runIfWaitingForDebugger", nil)
}

// readOnly are the methods that ask and do not change.
var readOnly = map[string]bool{http.MethodGet: true, http.MethodHead: true, http.MethodOptions: true}

// paused decides one request.
func (s *Session) paused(c *cdp.Conn, ev cdp.Event) {
	var p struct {
		ID      string `json:"requestId"`
		FrameID string `json:"frameId"`
		Type    string `json:"resourceType"`
		Request struct {
			URL    string `json:"url"`
			Method string `json:"method"`
		} `json:"request"`
	}
	if json.Unmarshal(ev.Params, &p) != nil || p.ID == "" {
		return
	}
	s.mu.Lock()
	allowed := s.opts.Hosts.AllowsURL(p.Request.URL)
	held := allowed && s.hold && !readOnly[p.Request.Method]
	page := p.Type == "Document" && p.FrameID == s.target
	if !allowed || held {
		s.block(Blocked{Method: p.Request.Method, URL: withoutQuery(p.Request.URL), Held: held, Page: page})
	} else if !readOnly[p.Request.Method] {
		s.sent++
	}
	s.mu.Unlock()

	switch {
	case allowed && !held:
		_ = c.Send(ev.Session, "Fetch.continueRequest", object{"requestId": p.ID})
	case p.Type == "Document":
		// "No content" leaves the page as it is, where a failure would
		// replace it with the browser's error page.
		_ = c.Send(ev.Session, "Fetch.fulfillRequest", object{"requestId": p.ID, "responseCode": http.StatusNoContent})
	default:
		_ = c.Send(ev.Session, "Fetch.failRequest", object{"requestId": p.ID, "errorReason": "BlockedByClient"})
	}
}

// maxBlocked bounds the list for a page that asks for a blocked address in a
// loop.
const maxBlocked = 50

// block records b. s.mu is held.
func (s *Session) block(b Blocked) {
	if len(s.blocked) < maxBlocked {
		s.blocked = append(s.blocked, b)
	}
}

func withoutQuery(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "an unreadable address"
	}
	u.RawQuery, u.Fragment, u.User = "", "", nil
	return u.String()
}

// dialog answers a page's alert, confirm or prompt, which otherwise stops the
// page for good. Leaving a page with unsaved input is always accepted: the
// robot goes where its steps say.
func (s *Session) dialog(c *cdp.Conn, ev cdp.Event) {
	var p struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(ev.Params, &p)
	s.mu.Lock()
	accept := s.accept || p.Type == "alert" || p.Type == "beforeunload"
	if p.Message != "" && len(s.dialogs) < maxBlocked {
		s.dialogs = append(s.dialogs, p.Message)
	}
	s.mu.Unlock()
	_ = c.Send(ev.Session, "Page.handleJavaScriptDialog", object{"accept": accept})
}

// activity keeps count of what the page is still waiting for.
func (s *Session) activity(ev cdp.Event) {
	var p struct {
		RequestID string `json:"requestId"`
		FrameID   string `json:"frameId"`
		Type      string `json:"type"`
	}
	if json.Unmarshal(ev.Params, &p) != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch ev.Method {
	case "Network.requestWillBeSent":
		// A stream stays open for as long as the page does.
		if p.Type == "EventSource" || p.Type == "Ping" {
			return
		}
		s.inflight[p.RequestID] = struct{}{}
	case "Network.loadingFinished", "Network.loadingFailed":
		delete(s.inflight, p.RequestID)
	case "Page.frameStartedLoading", "Page.frameStoppedLoading":
		if p.FrameID != s.target {
			return
		}
		s.loading = ev.Method == "Page.frameStartedLoading"
	}
	s.changed = time.Now()
}

const (
	quietFor    = 300 * time.Millisecond
	settleLimit = 10 * time.Second
	pollEvery   = 50 * time.Millisecond
)

// settle waits until the page has loaded and asked for nothing new for a
// moment, or for settleLimit: a page that polls never goes quiet.
func (s *Session) settle(ctx context.Context) error {
	s.mu.Lock()
	s.changed = time.Now()
	s.mu.Unlock()
	deadline := time.Now().Add(settleLimit)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		quiet := !s.loading && len(s.inflight) == 0 && time.Since(s.changed) >= quietFor
		s.mu.Unlock()
		if quiet {
			return nil
		}
		if err := s.pause(ctx); err != nil {
			return err
		}
	}
	s.mu.Lock()
	clear(s.inflight)
	s.mu.Unlock()
	return nil
}

func (s *Session) pause(ctx context.Context) error {
	t := time.NewTimer(pollEvery)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-s.conn.Done():
		return fmt.Errorf("the browser stopped: %w", cdp.ErrClosed)
	}
}
