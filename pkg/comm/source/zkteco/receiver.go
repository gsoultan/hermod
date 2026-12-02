// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package zkteco

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"sync"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	sourcebuf "github.com/gsoultan/hermod/pkg/comm/source"
)

// DefaultMaxBodyBytes bounds one upload. A clock sends its log in pieces; a
// full piece of punches is far below this.
const DefaultMaxBodyBytes int64 = 4 << 20

// validSerial is what a serial number may be. It names the clock in a URL and
// in the registry, so anything else is refused before it is used.
var validSerial = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// options is the handshake's answer. It asks for attendance and user changes
// and nothing else: no fingerprint, face or photo uploads. It sets nothing on
// the clock (no time zone, no clock time), so the clock stays as its owner
// configured it. ATTLOGStamp=None lets the clock send what it has not sent.
const options = "GET OPTION FROM: %s\n" +
	"ATTLOGStamp=None\n" +
	"OPERLOGStamp=9999\n" +
	"ErrorDelay=30\n" +
	"Delay=10\n" +
	"TransTimes=00:00;14:05\n" +
	"TransInterval=1\n" +
	"TransFlag=TransData AttLog OpLog EnrollUser ChgUser\n" +
	"Realtime=1\n" +
	"Encrypt=None\n"

// Default is the receiver the server mounts at /iclock/ and sources read from.
var Default = NewReceiver(1000)

// Receiver is the ADMS (push) endpoint ZKTeco clocks send to: the clock is
// set to this server's address and port in its Cloud Server / ADMS menu, and
// calls /iclock/cdata, /iclock/getrequest and /iclock/devicecmd.
//
// A clock is known by its serial number, and only a clock some Source reads
// is accepted. Hermod never sends a clock a command.
type Receiver struct {
	// MaxBodyBytes bounds one upload; DefaultMaxBodyBytes when 0.
	MaxBodyBytes int64

	paths *sourcebuf.PathRegistry

	mu     sync.Mutex
	clocks map[string]*clock
}

// NewReceiver returns a receiver that holds up to buffer punches per clock
// for a source that has not read them yet.
func NewReceiver(buffer int) *Receiver {
	return &Receiver{paths: sourcebuf.NewPathRegistry(buffer), clocks: map[string]*clock{}}
}

func (r *Receiver) register(s *Source) map[string]chan hermod.Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	chans := make(map[string]chan hermod.Message, len(s.serials))
	for _, sn := range s.serials {
		c, ok := r.clocks[sn]
		if !ok {
			c = &clock{sources: map[*Source][]netip.Prefix{}, names: map[string]string{}}
			r.clocks[sn] = c
		}
		c.sources[s] = s.allow
		chans[sn] = r.paths.Register(sn)
	}
	return chans
}

func (r *Receiver) unregister(s *Source) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for sn, ch := range s.chans {
		r.paths.Unregister(sn, ch)
		c := r.clocks[sn]
		if c == nil {
			continue
		}
		delete(c.sources, s)
		if len(c.sources) == 0 {
			delete(r.clocks, sn) // its names go with it
		}
	}
}

func (r *Receiver) name(sn, pin string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c := r.clocks[sn]; c != nil {
		return c.names[pin]
	}
	return ""
}

// admit is the clock's standing: 0 when it may send, else the status that
// refuses it.
func (r *Receiver) admit(sn string, addr netip.Addr) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.clocks[sn]
	switch {
	case c == nil:
		return http.StatusNotFound
	case !c.allows(addr):
		return http.StatusForbidden
	}
	return 0
}

func (r *Receiver) learn(sn string, users map[string]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c := r.clocks[sn]; c != nil {
		c.learn(users)
	}
}

// ServeHTTP answers a clock.
func (r *Receiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	sn := req.URL.Query().Get("SN")
	if !validSerial.MatchString(sn) {
		http.Error(w, "missing or invalid SN", http.StatusBadRequest)
		return
	}
	if code := r.admit(sn, remoteAddr(req)); code != 0 {
		http.Error(w, "this clock is not read by any workflow", code)
		return
	}
	switch strings.TrimSuffix(req.URL.Path, ".aspx") {
	case "/iclock/cdata":
		r.cdata(w, req, sn)
	case "/iclock/getrequest":
		text(w, "OK") // no commands, ever
	case "/iclock/devicecmd":
		_, _ = io.Copy(io.Discard, http.MaxBytesReader(w, req.Body, r.maxBody()))
		text(w, "OK")
	default:
		http.NotFound(w, req)
	}
}

func (r *Receiver) cdata(w http.ResponseWriter, req *http.Request, sn string) {
	if req.Method == http.MethodGet {
		text(w, fmt.Sprintf(options, sn))
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, r.maxBody()))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "upload too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "could not read the upload", http.StatusBadRequest)
		return
	}
	switch strings.ToUpper(req.URL.Query().Get("table")) {
	case "ATTLOG":
		r.attLog(w, sn, body)
	case "OPERLOG":
		r.learn(sn, ParseUsers(body))
		text(w, fmt.Sprintf("OK: %d", lines(body)))
	default:
		text(w, "OK") // photos and anything else: read and thrown away
	}
}

// attLog hands each punch to the clock's source. A punch it cannot hand over
// refuses the whole upload, so the clock sends it again; a punch it already
// handed over comes again with the same id.
func (r *Receiver) attLog(w http.ResponseWriter, sn string, body []byte) {
	punches, bad := ParseAttLog(sn, body)
	for _, p := range punches {
		raw, _ := json.Marshal(p)
		msg := message.AcquireMessage()
		msg.SetID(p.ID())
		msg.SetPayload(raw)
		err := r.paths.Dispatch(sn, msg)
		switch {
		case errors.Is(err, sourcebuf.ErrPathNotRegistered):
			http.Error(w, "this clock is not read by any workflow", http.StatusNotFound)
			return
		case err != nil:
			http.Error(w, "the workflow is behind; send again later", http.StatusServiceUnavailable)
			return
		}
	}
	text(w, fmt.Sprintf("OK: %d", len(punches)+bad))
}

func (r *Receiver) maxBody() int64 {
	if r.MaxBodyBytes > 0 {
		return r.MaxBodyBytes
	}
	return DefaultMaxBodyBytes
}

func remoteAddr(req *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(req.RemoteAddr)
	if err != nil {
		host = req.RemoteAddr
	}
	addr, _ := netip.ParseAddr(host)
	return addr
}

func lines(body []byte) int {
	n := 0
	for l := range strings.Lines(string(body)) {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	return n
}

// text answers a clock in plain text. The only request data that reaches s is
// the serial number, which ServeHTTP has already matched against validSerial.
func text(w http.ResponseWriter, s string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.WriteString(w, s) //nolint:gosec // G705: plain text with nosniff; the only request data in it is a validSerial-checked serial.
}
