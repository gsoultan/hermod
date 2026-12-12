// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package reader

import (
	"context"
	"errors"
	"net"
	"sync"
	"syscall"
	"testing"
	"time"
)

// flakyListener fails its first Accept calls with err, then accepts for real.
type flakyListener struct {
	net.Listener
	mu    sync.Mutex
	fails int
	err   error
}

func (f *flakyListener) Accept() (net.Conn, error) {
	f.mu.Lock()
	if f.fails > 0 {
		f.fails--
		f.mu.Unlock()
		return nil, f.err
	}
	f.mu.Unlock()
	return f.Listener.Accept()
}

// A TCP-listen device used to stop for good on any Accept error that was not
// the listener closing, such as running out of file descriptors for a
// moment: RunListener returned, its listener stayed open holding the port,
// and nothing read the device again until its settings changed.
func TestRunListenerKeepsAcceptingAfterATransientError(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var lc net.ListenConfig
	inner, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln := &flakyListener{Listener: inner, fails: 3, err: &net.OpError{Op: "accept", Err: syscall.EMFILE}}
	c := newCollected()
	done := make(chan struct{})
	go func() { defer close(done); RunListener(ctx, ln, Config{Emit: c.emit}) }()

	var d net.Dialer
	conn, err := d.DialContext(t.Context(), "tcp", inner.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, _ = conn.Write([]byte("still-here\n"))
	if got := c.wait(t, 1); got[0] != "still-here" {
		t.Fatalf("frames = %q", got)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("RunListener did not return after cancel")
	}
}

// A LAN peer must not be able to open connections without bound: each one
// costs a goroutine and read buffers. Past the limit they are refused.
func TestRunListenerBoundsConnections(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go RunListener(ctx, ln, Config{Emit: func([]byte, string, time.Time) {}})
	var d net.Dialer
	var conns []net.Conn
	defer func() {
		for _, c := range conns {
			_ = c.Close()
		}
	}()
	for range maxListenConns {
		c, err := d.DialContext(t.Context(), "tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
	}
	extra, err := d.DialContext(t.Context(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer extra.Close()
	_ = extra.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := extra.Read(make([]byte, 1)); err == nil || errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
		t.Fatalf("connection past the limit was kept open (read err %v)", err)
	}
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// stuckWriter never finishes a write, like a serial port held by hardware
// flow control, and has no write deadline to break it.
type stuckWriter struct{ release chan struct{} }

func (s stuckWriter) Write(p []byte) (int, error) {
	<-s.release
	return 0, errors.New("released")
}

// A command to a serial device whose write never finished used to hold its
// goroutine for ever, ignoring the context. The uplink waits for its
// commands when a session ends, so the agent never reconnected to Hermod.
func TestLinkSendGivesUpOnAWriteThatNeverFinishes(t *testing.T) {
	l := NewLink()
	w := stuckWriter{release: make(chan struct{})}
	defer close(w.release)
	detach := l.attach(w)
	defer detach()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := l.Send(ctx, []byte("x"), 0); done <- err }()
	select {
	case err := <-done:
		var we *WrittenError
		if !errors.As(err, &we) {
			t.Fatalf("err = %v; want a WrittenError (the bytes may have gone)", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Send is still waiting on a write that will never finish")
	}
}
