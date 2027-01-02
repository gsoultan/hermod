// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package browser

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
)

// Hosts is the list of websites a run may reach. An entry is a host name
// ("erp.example.com"), every name under one ("*.example.com", which does not
// include example.com itself), or either with a port ("erp.local:8069").
// Without a port an entry covers every port.
type Hosts []hostEntry

type hostEntry struct {
	name     string
	port     string
	wildcard bool
}

// hostName is a DNS name or an IPv4 address; an IPv6 address goes in
// brackets and is checked on its own.
var hostName = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?(\.[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?)*$`)

// ParseHosts reads a host list. An empty list is an error, and so is an entry
// that would allow everything: a robot holds logins, and a page it opens can
// send it anywhere.
func ParseHosts(entries []string) (Hosts, error) {
	var out Hosts
	for _, raw := range entries {
		raw = strings.ToLower(strings.TrimSpace(raw))
		if raw == "" {
			continue
		}
		e, err := parseHost(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if len(out) == 0 {
		return nil, errors.New("list at least one website the robot may open")
	}
	return out, nil
}

func parseHost(raw string) (hostEntry, error) {
	bad := func() (hostEntry, error) {
		return hostEntry{}, fmt.Errorf("%q is not a website name; write it like erp.example.com, *.example.com or erp.local:8069", raw)
	}
	if strings.Contains(raw, "://") || strings.ContainsAny(raw, "/?#@ ") {
		return bad()
	}
	e := hostEntry{name: raw}
	if h, p, err := net.SplitHostPort(raw); err == nil {
		if p == "" {
			return bad()
		}
		e.name, e.port = h, p
	} else {
		e.name = strings.TrimSuffix(strings.TrimPrefix(raw, "["), "]")
	}
	if rest, ok := strings.CutPrefix(e.name, "*."); ok {
		e.name, e.wildcard = rest, true
		if !strings.Contains(rest, ".") {
			return hostEntry{}, fmt.Errorf("%q covers too many websites; name the company's own domain, like *.example.com", raw)
		}
	}
	if net.ParseIP(e.name) == nil && !hostName.MatchString(e.name) {
		return bad()
	}
	return e, nil
}

// Allows reports whether host, on port, is in the list.
func (h Hosts) Allows(host, port string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	for _, e := range h {
		if e.port != "" && e.port != port {
			continue
		}
		if host == e.name && !e.wildcard {
			return true
		}
		if e.wildcard && strings.HasSuffix(host, "."+e.name) {
			return true
		}
	}
	return false
}

var defaultPorts = map[string]string{"http": "80", "ws": "80", "https": "443", "wss": "443"}

// AllowsURL reports whether raw is a web address in the list. data: and blob:
// addresses carry their own content and reach nothing, so they pass.
func (h Hosts) AllowsURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "data", "blob":
		return true
	}
	port, web := defaultPorts[u.Scheme]
	if !web {
		return false
	}
	if p := u.Port(); p != "" {
		port = p
	}
	return h.Allows(u.Hostname(), port)
}

// patterns is the list as the page script reads it.
func (h Hosts) patterns() []map[string]any {
	out := make([]map[string]any, 0, len(h))
	for _, e := range h {
		out = append(out, map[string]any{"name": e.name, "port": e.port, "wildcard": e.wildcard})
	}
	return out
}
