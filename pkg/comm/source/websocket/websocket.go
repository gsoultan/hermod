// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package websocket

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/rand"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/guard"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/comm/reply"
	sourcebuf "github.com/gsoultan/hermod/pkg/comm/source"

	"github.com/gsoultan/hermod/pkg/infra/sqlident"
)

// Source is a client-mode WebSocket source that dials a ws/wss URL and
// produces one message per received text frame. The frame is expected to be a
// JSON envelope with optional fields; raw payload is placed into Message.Payload.
type Source struct {
	// Config
	url               string
	headers           map[string]string
	subprotocols      []string
	connectTimeout    time.Duration
	readTimeout       time.Duration
	heartbeatInterval time.Duration
	reconnectBase     time.Duration
	reconnectMax      time.Duration
	maxMessageBytes   int64
	tlsCfg            *tls.Config
	pinSHA256         string // base64-encoded SHA256 of leaf cert

	// Runtime
	mu   sync.Mutex
	dlr  websocket.Dialer
	conn *websocket.Conn
	out  chan hermod.Message
	quit chan struct{}

	// wait and timeout make the source answer each frame it reads; see answer.
	wait    bool
	timeout time.Duration
	// writeMu serialises data frames written to the connection. Answers are
	// written by one goroutine per frame, and a connection takes one writer at
	// a time.
	writeMu sync.Mutex

	// fault holds a panic recovered on the read loop or an answer goroutine,
	// for Read. Unrecovered, either ended the process and every workflow on it.
	fault guard.Fault

	// startOnce keeps the read loop to exactly one goroutine. Read is called
	// once per message by the engine, so starting the loop on the way past
	// started one per message — each dialling the endpoint and reading the same
	// connection, which gorilla/websocket does not allow.
	startOnce sync.Once
	// closeOnce lets Close be called more than once, as shutdown paths do,
	// without closing an already-closed channel.
	closeOnce sync.Once
	// stopLoop cancels the loop's own context, so a dial in progress does not
	// outlive Close.
	stopLoop context.CancelFunc
}

// result is the frame a synchronous source writes back for a frame it read.
type result struct {
	// ID is the id of the frame being answered, empty if it carried none.
	ID     string `json:"id"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	// Record is the message as the workflow left it.
	Record json.RawMessage `json:"record,omitempty"`
}

type envelope struct {
	ID       string            `json:"id"`
	Op       string            `json:"op"`
	Table    string            `json:"table,omitempty"`
	Schema   string            `json:"schema,omitempty"`
	Payload  json.RawMessage   `json:"payload,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

func New(url string, headers map[string]string, subprotocols []string, connectTimeout, readTimeout, heartbeatInterval, reconnectBase, reconnectMax time.Duration, maxMessageBytes int64) *Source {
	if reconnectBase <= 0 {
		reconnectBase = time.Second
	}
	if reconnectMax <= 0 {
		reconnectMax = 30 * time.Second
	}
	// The dial wraps its context in WithTimeout(ctx, connectTimeout), and zero
	// makes that deadline already-passed: a source that can never connect. The
	// factory parses an absent connect_timeout into exactly that zero. The
	// read timeout needs no default — zero there means "no read deadline",
	// which is guarded where it is used.
	if connectTimeout <= 0 {
		connectTimeout = 30 * time.Second
	}
	s := &Source{
		url:               url,
		headers:           headers,
		subprotocols:      subprotocols,
		connectTimeout:    connectTimeout,
		readTimeout:       readTimeout,
		heartbeatInterval: heartbeatInterval,
		reconnectBase:     reconnectBase,
		reconnectMax:      reconnectMax,
		maxMessageBytes:   maxMessageBytes,
		dlr:               websocket.Dialer{Subprotocols: subprotocols},
		out:               make(chan hermod.Message, sourcebuf.DefaultSourceBuffer),
		quit:              make(chan struct{}),
	}
	return s
}

// SetTLSConfig allows providing a custom TLS configuration (custom roots, SNI, etc.).
func (s *Source) SetTLSConfig(cfg *tls.Config, pinSHA256 string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tlsCfg = cfg
	s.pinSHA256 = pinSHA256
}

// SetResponse makes the source answer each frame it reads with what the
// workflow did with it, on the connection the frame arrived on. timeout is how
// long it waits for the workflow before answering "pending". Call it before
// the first Read.
func (s *Source) SetResponse(wait bool, timeout time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wait = wait
	s.timeout = timeout
}

// emit hands a message read from c to the engine, and when the source answers
// its frames, arranges for frameID to be answered. It reports false when the
// source is stopping.
func (s *Source) emit(ctx context.Context, c *websocket.Conn, frameID string, m hermod.Message, wait bool, timeout time.Duration) bool {
	var pending *reply.Pending
	if wait {
		// Registered before the message is handed over, or a fast workflow
		// could finish first and answer nobody.
		p, err := reply.Expect(m)
		if err != nil {
			// Too many answers are already being waited for. The frame is
			// still processed; the server is told its result will not follow.
			s.write(c, result{ID: frameID, Status: "pending", Error: err.Error()})
		}
		pending = p
	}
	select {
	case s.out <- m:
	case <-ctx.Done():
		if pending != nil {
			pending.Cancel()
		}
		return false
	}
	if pending != nil {
		go s.answer(ctx, c, frameID, pending, timeout)
	}
	return true
}

// answer waits for the workflow to finish with one frame and writes the result
// back on the connection the frame arrived on. If that connection has gone, the
// answer goes nowhere: a reconnect is a new conversation.
func (s *Source) answer(ctx context.Context, c *websocket.Conn, frameID string, pending *reply.Pending, timeout time.Duration) {
	defer guard.Recover("websocket answer", s.fault.Set)
	defer pending.Cancel()
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	outcome, err := pending.Wait(waitCtx)
	if err != nil {
		if ctx.Err() != nil {
			return // the source is stopping
		}
		// The wait ran out. The frame is still the workflow's, so this is not
		// a failure: a server that resends a failure sends the record twice.
		s.write(c, result{ID: frameID, Status: "pending"})
		return
	}
	s.write(c, result{ID: frameID, Status: string(outcome.Status), Error: outcome.Error, Record: outcome.Record})
}

// write sends one result frame. A failed write is not reported anywhere: the
// read loop finds a broken connection on its next read and reconnects.
func (s *Source) write(c *websocket.Conn, r result) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_ = c.WriteJSON(r)
}

func (s *Source) connect(ctx context.Context) error {
	hdr := http.Header{}
	for k, v := range s.headers {
		hdr.Set(k, v)
	}
	cctx, cancel := context.WithTimeout(ctx, s.connectTimeout)
	defer cancel()
	if s.tlsCfg != nil {
		s.dlr.TLSClientConfig = s.tlsCfg
	}
	c, resp, err := s.dlr.DialContext(cctx, s.url, hdr)
	if resp != nil && resp.Body != nil {
		// The handshake response body is unused; close it to avoid leaking the connection.
		_ = resp.Body.Close()
	}
	if err != nil {
		return err
	}
	// Optional pin check
	if s.pinSHA256 != "" {
		if tc, ok := c.UnderlyingConn().(*tls.Conn); ok {
			state := tc.ConnectionState()
			if len(state.PeerCertificates) > 0 {
				sum := sha256.Sum256(state.PeerCertificates[0].Raw)
				got := base64.StdEncoding.EncodeToString(sum[:])
				if got != s.pinSHA256 {
					_ = c.Close()
					return errors.New("websocket tls pin mismatch")
				}
			}
		}
	}
	s.conn = c
	if s.maxMessageBytes > 0 {
		s.conn.SetReadLimit(s.maxMessageBytes)
	}
	if s.heartbeatInterval > 0 {
		_ = s.conn.SetReadDeadline(time.Now().Add(2*s.heartbeatInterval + 10*time.Second))
		s.conn.SetPongHandler(func(string) error {
			return s.conn.SetReadDeadline(time.Now().Add(2*s.heartbeatInterval + 10*time.Second))
		})
	}
	return nil
}

func (s *Source) loop(ctx context.Context) {
	defer guard.Recover("websocket reader", s.fault.Set)
	// Read once, here. The field is not reassigned for the life of the source,
	// but reading it on every pass was an unsynchronised read of a field Close
	// wrote — and when Close set it to nil, a loop that read it afterwards
	// selected on a nil channel, which never fires, fell through to the default
	// case and kept reconnecting to a source that had been closed.
	s.mu.Lock()
	quit := s.quit
	wait, timeout := s.wait, s.timeout
	s.mu.Unlock()

	backoff := s.reconnectBase
	for {
		select {
		case <-quit:
			return
		case <-ctx.Done():
			return
		default:
		}

		s.mu.Lock()
		if s.conn == nil {
			if err := s.connect(ctx); err != nil {
				s.mu.Unlock()
				// Exponential backoff with jitter (50%)
				jitter := time.Duration(rand.Int63n(int64(backoff / 2)))
				time.Sleep(backoff + jitter)
				if backoff < s.reconnectMax {
					backoff *= 2
					if backoff > s.reconnectMax {
						backoff = s.reconnectMax
					}
				}
				continue
			}
			backoff = s.reconnectBase
		}
		c := s.conn
		s.mu.Unlock()

		if s.heartbeatInterval > 0 {
			_ = c.SetReadDeadline(time.Now().Add(2*s.heartbeatInterval + 10*time.Second))
		} else if s.readTimeout > 0 {
			_ = c.SetReadDeadline(time.Now().Add(s.readTimeout))
		}

		msgType, data, err := c.ReadMessage()
		if err != nil {
			s.mu.Lock()
			_ = c.Close()
			s.conn = nil
			s.mu.Unlock()
			continue
		}
		if msgType != websocket.TextMessage && msgType != websocket.BinaryMessage {
			continue
		}

		var env envelope
		if err := json.Unmarshal(data, &env); err != nil {
			// Not an envelope: treat entire frame as payload
			m := message.AcquireMessage()
			m.SetPayload(data)
			if !s.emit(ctx, c, "", m, wait, timeout) {
				return
			}
			continue
		}
		m := message.AcquireMessage()
		if env.ID != "" {
			// we can set as metadata; DefaultMessage has internal ID generator
			m.SetMetadata("ws_id", env.ID)
		}
		if len(env.Payload) > 0 {
			m.SetPayload(env.Payload)
		}
		if env.Op != "" {
			// optional operation mapping
			switch env.Op {
			case string(hermod.OpCreate):
				m.SetOperation(hermod.OpCreate)
			case string(hermod.OpUpdate):
				m.SetOperation(hermod.OpUpdate)
			case string(hermod.OpDelete):
				m.SetOperation(hermod.OpDelete)
			case string(hermod.OpSnapshot):
				m.SetOperation(hermod.OpSnapshot)
			}
		}
		// The table and schema on a message are not just labels: a SQL sink with
		// no table configured falls back to them, and they are interpolated into
		// the statement because no driver accepts a placeholder for an
		// identifier. Taking them unvalidated from a wire frame let a peer choose
		// what got pasted into an INSERT or MERGE against the destination
		// database. Drop anything that is not a plain identifier rather than
		// failing the message — the payload is still deliverable, it just does
		// not get to name its own table.
		if env.Table != "" {
			if err := sqlident.Validate(env.Table); err == nil {
				m.SetTable(env.Table)
			}
		}
		if env.Schema != "" {
			if err := sqlident.Validate(env.Schema); err == nil {
				m.SetSchema(env.Schema)
			}
		}
		for k, v := range env.Metadata {
			// The reply id names the waiter for a message. It is set by emit,
			// and never taken from a frame.
			if k == reply.MetaReplyID {
				continue
			}
			m.SetMetadata(k, v)
		}
		if !s.emit(ctx, c, env.ID, m, wait, timeout) {
			return
		}
	}
}

func (s *Source) Read(ctx context.Context) (hermod.Message, error) {
	// Start loop on first Read
	s.mu.Lock()
	if s.out == nil {
		s.out = make(chan hermod.Message, sourcebuf.DefaultSourceBuffer)
	}
	if s.quit == nil {
		s.quit = make(chan struct{})
	}
	s.mu.Unlock()

	// Exactly one loop, for the life of the source rather than of this call.
	//
	// The context is detached from this Read's: the loop outlives any single
	// call, so cancelling one read must not tear down the connection the next
	// one needs. Close cancels it.
	s.startOnce.Do(func() {
		loopCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		s.mu.Lock()
		s.stopLoop = cancel
		s.mu.Unlock()
		go s.loop(loopCtx)
	})

	select {
	case m := <-s.out:
		return m, nil
	case <-s.fault.Done():
		return nil, s.fault.Err()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Ack is a no-op for client-mode WS source.
func (s *Source) Ack(ctx context.Context, msg hermod.Message) error { return nil }

func (s *Source) Ping(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil {
		return nil
	}
	deadline := time.Now().Add(5 * time.Second)
	return s.conn.WriteControl(websocket.PingMessage, []byte("ping"), deadline)
}

func (s *Source) Close() error {
	// The quit channel is closed but never set to nil: the loop reads that field
	// to know when to stop, and replacing it with nil is how a closed source
	// carried on reconnecting.
	s.closeOnce.Do(func() {
		s.mu.Lock()
		quit, stop := s.quit, s.stopLoop
		s.mu.Unlock()

		if quit != nil {
			close(quit)
		}
		if stop != nil {
			stop()
		}
	})

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != nil {
		err := s.conn.Close()
		s.conn = nil
		return err
	}
	return nil
}
