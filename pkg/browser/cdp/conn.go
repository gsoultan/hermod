// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package cdp speaks the Chrome DevTools Protocol over one WebSocket: calls
// with an answer, sends without one, and events, for any number of sessions.
//
// It knows nothing about pages; pkg/browser builds those on top of it.
package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// maxMessage bounds one protocol message. A full-page table or a screenshot
// is the largest thing asked for; a page that makes a bigger answer fails the
// run rather than filling the process.
const maxMessage = 32 << 20

// writeTimeout bounds one write, so a browser that stopped reading fails the
// run instead of holding it.
const writeTimeout = 15 * time.Second

// ErrClosed is returned for a call on a connection that has ended.
var ErrClosed = errors.New("the browser closed the connection")

// Error is the browser refusing a call.
type Error struct {
	Method  string `json:"-"`
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return fmt.Sprintf("browser: %s: %s", e.Method, e.Message) }

// Event is something the browser reports on its own.
type Event struct {
	Session string
	Method  string
	Params  json.RawMessage
}

// Handler receives every event, in order, on the connection's read loop. It
// must not call Call, whose answer that same loop has to read; Send is for
// answering an event.
type Handler func(c *Conn, ev Event)

// Conn is one DevTools connection. It is safe for concurrent use.
type Conn struct {
	ws      *websocket.Conn
	handler Handler

	writeMu sync.Mutex

	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan reply
	err     error
	done    chan struct{}
}

type request struct {
	ID        int64  `json:"id"`
	SessionID string `json:"sessionId,omitempty"`
	Method    string `json:"method"`
	Params    any    `json:"params,omitempty"`
}

type frame struct {
	ID        int64           `json:"id"`
	SessionID string          `json:"sessionId"`
	Method    string          `json:"method"`
	Params    json.RawMessage `json:"params"`
	Result    json.RawMessage `json:"result"`
	Error     *Error          `json:"error"`
}

type reply struct {
	result json.RawMessage
	err    *Error
}

// Dial connects to a browser's DevTools WebSocket. A non-empty hostHeader is
// sent as Host: Chrome refuses a DevTools request whose Host is a name other
// than localhost, which is what a container's service name is.
func Dial(ctx context.Context, url, hostHeader string, handler Handler) (*Conn, error) {
	header := http.Header{}
	if hostHeader != "" {
		header.Set("Host", hostHeader)
	}
	d := websocket.Dialer{HandshakeTimeout: writeTimeout, Proxy: nil}
	ws, resp, err := d.DialContext(ctx, url, header)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("could not connect to the browser: %w", err)
	}
	ws.SetReadLimit(maxMessage)
	c := &Conn{ws: ws, handler: handler, pending: map[int64]chan reply{}, done: make(chan struct{})}
	go c.read()
	return c, nil
}

// Done is closed when the connection ends.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Close ends the connection. It may be called more than once.
func (c *Conn) Close() error {
	c.fail(ErrClosed)
	return nil
}

func (c *Conn) fail(err error) {
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return
	}
	c.err = err
	close(c.done)
	c.mu.Unlock()
	_ = c.ws.Close()
}

func (c *Conn) read() {
	for {
		_, raw, err := c.ws.ReadMessage()
		if err != nil {
			c.fail(fmt.Errorf("%w: %w", ErrClosed, err))
			return
		}
		var f frame
		if json.Unmarshal(raw, &f) != nil {
			continue
		}
		if f.ID != 0 {
			c.answer(f)
			continue
		}
		if c.handler != nil && f.Method != "" {
			c.handler(c, Event{Session: f.SessionID, Method: f.Method, Params: f.Params})
		}
	}
}

func (c *Conn) answer(f frame) {
	c.mu.Lock()
	ch := c.pending[f.ID]
	delete(c.pending, f.ID)
	c.mu.Unlock()
	if ch != nil {
		ch <- reply{result: f.Result, err: f.Error}
	}
}

// register allocates an id, and a place for its answer when wait is set.
func (c *Conn) register(wait bool) (int64, chan reply, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return 0, nil, c.err
	}
	c.nextID++
	if !wait {
		return c.nextID, nil, nil
	}
	ch := make(chan reply, 1)
	c.pending[c.nextID] = ch
	return c.nextID, ch, nil
}

func (c *Conn) write(r request) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.ws.SetWriteDeadline(time.Now().Add(writeTimeout))
	return c.ws.WriteMessage(websocket.TextMessage, raw)
}

// Send makes a call without waiting for, or learning, its answer.
func (c *Conn) Send(session, method string, params any) error {
	id, _, err := c.register(false)
	if err != nil {
		return err
	}
	return c.write(request{ID: id, SessionID: session, Method: method, Params: params})
}

// Call makes a call in session ("" for the browser itself) and decodes its
// answer into out, which may be nil.
func (c *Conn) Call(ctx context.Context, session, method string, params, out any) error {
	id, ch, err := c.register(true)
	if err != nil {
		return err
	}
	if err := c.write(request{ID: id, SessionID: session, Method: method, Params: params}); err != nil {
		c.forget(id)
		return fmt.Errorf("browser: %s: %w", method, err)
	}
	select {
	case r := <-ch:
		if r.err != nil {
			r.err.Method = method
			return r.err
		}
		if out == nil {
			return nil
		}
		return json.Unmarshal(r.result, out)
	case <-ctx.Done():
		c.forget(id)
		return ctx.Err()
	case <-c.done:
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.err
	}
}

func (c *Conn) forget(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}
