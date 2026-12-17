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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gsoultan/hermod/pkg/infra/httpclient"
)

// fetchTimeout bounds one API call, connection to last byte.
const fetchTimeout = 10 * time.Second

// NewClient is the client option APIs are called with. A form's choices are
// shown to the public, so the address must not reach this host's own
// services or the cloud metadata endpoint: it refuses loopback, link-local,
// unspecified and multicast addresses, checked on the address actually
// dialled (after DNS, on every redirect). A private network address is
// allowed: an internal API is the ordinary case for a self-hosted Hermod.
// It takes no proxy from the environment, which would dial the proxy
// instead and skip the check.
func NewClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: refuseInternal}
	return &http.Client{
		Timeout: fetchTimeout,
		Transport: &http.Transport{
			DialContext:           dialer.DialContext,
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: fetchTimeout,
			MaxIdleConns:          20,
			IdleConnTimeout:       60 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("the API redirected too many times")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return errors.New("the API redirected away from http(s)")
			}
			return nil
		},
	}
}

// refuseInternal is the dialer's check on the resolved address.
func refuseInternal(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("refusing to connect to %s", host)
	}
	if blockedIP(ip) {
		return fmt.Errorf("an option API may not reach %s: loopback, link-local and metadata addresses are refused", ip)
	}
	return nil
}

func blockedIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast()
}

// fetchAPI calls the API and reads the choices out of its JSON reply.
func fetchAPI(ctx context.Context, client *http.Client, s Source, headers map[string]string) ([]Option, error) {
	req, err := newRequest(ctx, s, headers)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, httpclient.RedactURLError(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("the API answered %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading the API's reply: %w", err)
	}
	if len(raw) > maxResponseBytes {
		return nil, fmt.Errorf("the API's reply is larger than %d KB", maxResponseBytes>>10)
	}
	return parseReply(raw, s)
}

// newRequest builds the call: an http(s) address, the headers, and a JSON
// body for a POST.
func newRequest(ctx context.Context, s Source, headers map[string]string) (*http.Request, error) {
	u, err := url.Parse(strings.TrimSpace(s.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("the API address must be an http or https URL")
	}
	var body io.Reader
	if s.method() == "POST" && s.Body != "" {
		body = strings.NewReader(s.Body)
	}
	req, err := http.NewRequestWithContext(ctx, s.method(), u.String(), body)
	if err != nil {
		return nil, httpclient.RedactURLError(err)
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

// parseReply finds the list at ItemsPath and makes an option of each item.
func parseReply(raw []byte, s Source) ([]Option, error) {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, errors.New("the API's reply is not JSON")
	}
	list, ok := walk(doc, s.ItemsPath).([]any)
	if !ok {
		if s.ItemsPath == "" {
			return nil, errors.New("the API's reply is not a list; set the path to the list")
		}
		return nil, fmt.Errorf("no list found at %q in the API's reply", s.ItemsPath)
	}
	labelPath := s.LabelPath
	if labelPath == "" {
		labelPath = s.ValuePath
	}
	out := make([]Option, 0, min(len(list), MaxOptions))
	seen := map[string]bool{}
	for _, item := range list {
		if len(out) >= MaxOptions {
			break
		}
		value, vok := scalar(walk(item, s.ValuePath))
		if !vok {
			continue
		}
		label, _ := scalar(walk(item, labelPath))
		out = add(out, seen, value, label)
	}
	return out, nil
}

// walk follows a dot path ("data.items", "user.name", "rows.0.id") into a
// decoded JSON value. An empty path is the value itself.
func walk(v any, path string) any {
	if path == "" {
		return v
	}
	for part := range strings.SplitSeq(path, ".") {
		switch x := v.(type) {
		case map[string]any:
			v = x[part]
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(x) {
				return nil
			}
			v = x[i]
		default:
			return nil
		}
	}
	return v
}

// scalar is a JSON string, number or boolean as text.
func scalar(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case json.Number:
		return x.String(), true
	case bool:
		return strconv.FormatBool(x), true
	}
	return "", false
}
