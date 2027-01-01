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
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Environment settings. They belong to whoever runs the worker, never to a
// workflow: a workflow that could name a program to start, or a DevTools
// endpoint to connect to, could run anything.
const (
	// EnvURL is a running browser's DevTools address, http(s):// or ws(s)://.
	EnvURL = "HERMOD_BROWSER_URL"
	// EnvPath is the browser program to start for each run.
	EnvPath = "HERMOD_BROWSER_PATH"
	// EnvMax is how many runs may be open at once in this process.
	EnvMax = "HERMOD_BROWSER_MAX"
	// EnvNoSandbox turns Chrome's own sandbox off, which Chrome needs when it
	// runs as root. It weakens the isolation of the pages a robot opens.
	EnvNoSandbox = "HERMOD_BROWSER_NO_SANDBOX"
)

const (
	defaultMax   = 2
	startTimeout = 30 * time.Second
	stopTimeout  = 3 * time.Second
)

// ErrNoBrowser means this worker has no browser to run a robot in.
var ErrNoBrowser = errors.New("this Hermod worker has no browser: install Chrome or Chromium on it, or set " +
	EnvURL + " to a headless Chrome container")

// Launcher gives each run a browser.
type Launcher struct {
	url       string
	path      string
	noSandbox bool
	slots     chan struct{}
}

// NewLauncher reads the worker's browser settings.
func NewLauncher(getenv func(string) string) *Launcher {
	limit := defaultMax
	if n, err := strconv.Atoi(strings.TrimSpace(getenv(EnvMax))); err == nil && n > 0 {
		limit = n
	}
	off, _ := strconv.ParseBool(strings.TrimSpace(getenv(EnvNoSandbox)))
	return &Launcher{
		url:       strings.TrimSpace(getenv(EnvURL)),
		path:      strings.TrimSpace(getenv(EnvPath)),
		noSandbox: off,
		slots:     make(chan struct{}, limit),
	}
}

// Available reports why no run could start, or nil.
func (l *Launcher) Available() error {
	if l.url != "" {
		return nil
	}
	_, err := l.program()
	return err
}

// program is the browser to start.
func (l *Launcher) program() (string, error) {
	if l.path != "" {
		p, err := exec.LookPath(l.path)
		if err != nil {
			return "", fmt.Errorf("%s: %w", EnvPath, err)
		}
		return p, nil
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome-headless-shell", "headless-shell", "chrome", "msedge"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	for _, p := range installedAt(runtime.GOOS) {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", ErrNoBrowser
}

// installedAt is where an installer puts Chrome or Edge off the PATH.
func installedAt(goos string) []string {
	switch goos {
	case "darwin":
		return []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		}
	case "windows":
		var out []string
		for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
			if root != "" {
				out = append(out,
					filepath.Join(root, `Google\Chrome\Application\chrome.exe`),
					filepath.Join(root, `Microsoft\Edge\Application\msedge.exe`))
			}
		}
		return out
	}
	return nil
}

// acquire waits for a free slot and returns how long that took.
func (l *Launcher) acquire(ctx context.Context) (time.Duration, error) {
	select {
	case l.slots <- struct{}{}:
		return 0, nil
	default:
	}
	began := time.Now()
	select {
	case l.slots <- struct{}{}:
		return time.Since(began), nil
	case <-ctx.Done():
		return time.Since(began), fmt.Errorf("waiting for a free browser (%d may run at once, %s): %w", cap(l.slots), EnvMax, ctx.Err())
	}
}

func (l *Launcher) release() { <-l.slots }

// endpoint is a browser to connect to, and how to end it.
type endpoint struct {
	ws   string
	host string
	stop func()
}

func (l *Launcher) endpoint(ctx context.Context, hosts Hosts) (endpoint, error) {
	if l.url != "" {
		return remote(ctx, l.url)
	}
	return l.start(ctx, hosts)
}

// remote finds the WebSocket address of a browser that is already running.
func remote(ctx context.Context, raw string) (endpoint, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return endpoint{}, fmt.Errorf("%s is not an address", EnvURL)
	}
	stop := func() {}
	switch u.Scheme {
	case "ws", "wss":
		return endpoint{ws: raw, stop: stop}, nil
	case "http", "https":
	default:
		return endpoint{}, fmt.Errorf("%s must start with http://, https://, ws:// or wss://", EnvURL)
	}
	host := localHost(u)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.JoinPath("json/version").String(), nil)
	if err != nil {
		return endpoint{}, err
	}
	req.Host = host
	client := &http.Client{Timeout: startTimeout, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Do(req)
	if err != nil {
		return endpoint{}, fmt.Errorf("could not reach the browser at %s: %w", u.Redacted(), err)
	}
	defer func() { _ = resp.Body.Close() }()
	var v struct {
		WS string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&v); err != nil || v.WS == "" {
		return endpoint{}, fmt.Errorf("%s answered %s, not like a browser's DevTools", u.Redacted(), resp.Status)
	}
	ws, err := url.Parse(v.WS)
	if err != nil {
		return endpoint{}, fmt.Errorf("the browser named a DevTools address that is not one: %w", err)
	}
	// The browser names itself by the Host it was asked with; the address
	// that works from here is the one it was reached on.
	ws.Host = u.Host
	ws.Scheme = map[string]string{"http": "ws", "https": "wss"}[u.Scheme]
	return endpoint{ws: ws.String(), host: host, stop: stop}, nil
}

// localHost is the Host header that Chrome's DevTools accepts for u: a name
// other than localhost is refused, as a defence against DNS rebinding.
func localHost(u *url.URL) string {
	if u.Scheme != "http" || net.ParseIP(u.Hostname()) != nil {
		return u.Host
	}
	if p := u.Port(); p != "" {
		return net.JoinHostPort("localhost", p)
	}
	return "localhost"
}

var listening = regexp.MustCompile(`DevTools listening on (ws://\S+)`)

// start runs a browser for one run, with a profile that is deleted after it
// and the gate as its only way out.
func (l *Launcher) start(ctx context.Context, hosts Hosts) (endpoint, error) {
	program, err := l.program()
	if err != nil {
		return endpoint{}, err
	}
	profile, err := os.MkdirTemp("", "hermod-browser-")
	if err != nil {
		return endpoint{}, fmt.Errorf("no room for a browser profile: %w", err)
	}
	g, err := newGate(hosts)
	if err != nil {
		_ = os.RemoveAll(profile)
		return endpoint{}, fmt.Errorf("could not start the browser's proxy: %w", err)
	}
	// Not CommandContext: stop ends it, after asking it to close.
	cmd := exec.Command(program, l.args(profile, g.addr())...) //nolint:gosec,noctx // the worker's own setting, never a workflow's
	cmd.Env = browserEnv(profile)
	cmd.Dir = profile
	stderr, err := cmd.StderrPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		g.close()
		_ = os.RemoveAll(profile)
		return endpoint{}, fmt.Errorf("could not start the browser: %w", err)
	}
	exited := make(chan struct{})
	found := make(chan string, 1)
	go watch(cmd, stderr, found, exited)
	ep := endpoint{stop: func() { stop(cmd, exited, g, profile) }}

	timer := time.NewTimer(startTimeout)
	defer timer.Stop()
	select {
	case line := <-found:
		if ws, ok := strings.CutPrefix(line, "ws://"); ok {
			ep.ws = "ws://" + ws
			return ep, nil
		}
		ep.stop()
		return endpoint{}, fmt.Errorf("the browser did not start: %s", line)
	case <-timer.C:
		ep.stop()
		return endpoint{}, fmt.Errorf("the browser did not start within %s", startTimeout)
	case <-ctx.Done():
		ep.stop()
		return endpoint{}, ctx.Err()
	}
}

// watch reports the DevTools address, or the last thing the browser said
// before it ended, and drains the rest so the browser never blocks on it.
func watch(cmd *exec.Cmd, stderr io.Reader, found chan<- string, exited chan<- struct{}) {
	defer close(exited)
	sc := bufio.NewScanner(stderr)
	sc.Buffer(make([]byte, 0, 4096), 1<<20)
	last, sent := "it ended without a word", false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if m := listening.FindStringSubmatch(line); m != nil && !sent {
			found <- m[1]
			sent = true
		}
		if line != "" && !sent {
			last = line
		}
	}
	_, _ = io.Copy(io.Discard, stderr)
	_ = cmd.Wait()
	if !sent {
		found <- last
	}
}

// stop ends a browser that was already asked to close, and removes what it
// leaves behind.
func stop(cmd *exec.Cmd, exited <-chan struct{}, g *gate, profile string) {
	select {
	case <-exited:
	case <-time.After(stopTimeout):
		_ = cmd.Process.Kill()
		// A helper process that outlives the browser holds its output open;
		// it is not worth holding the workflow for.
		select {
		case <-exited:
		case <-time.After(stopTimeout):
		}
	}
	g.close()
	// Chrome's helpers can still be writing for a moment after it ends.
	for range 10 {
		if os.RemoveAll(profile) == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (l *Launcher) args(profile, proxy string) []string {
	args := []string{
		"--headless=new",
		"--remote-debugging-port=0",
		"--user-data-dir=" + profile,
		"--proxy-server=http://" + proxy,
		// Chrome sends loopback addresses around a proxy unless told not to.
		"--proxy-bypass-list=<-loopback>",
		"--force-webrtc-ip-handling-policy=disable_non_proxied_udp",
		"--disable-quic",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-networking",
		"--disable-component-update",
		"--disable-component-extensions-with-background-pages",
		"--disable-default-apps",
		"--disable-extensions",
		"--disable-sync",
		"--disable-dev-shm-usage",
		"--disable-search-engine-choice-screen",
		"--metrics-recording-only",
		"--mute-audio",
		"--password-store=basic",
		"--use-mock-keychain",
		"--window-size=" + strconv.Itoa(viewWidth) + "," + strconv.Itoa(viewHeight),
	}
	if l.noSandbox {
		args = append(args, "--no-sandbox")
	}
	return append(args, "about:blank")
}

// browserEnv is what the browser inherits. It is a short list on purpose:
// Hermod's own environment holds database passwords and its master key.
func browserEnv(profile string) []string {
	env := []string{"HOME=" + profile}
	for _, k := range []string{"PATH", "LANG", "LC_ALL", "TZ", "TMPDIR", "TEMP", "TMP", "SystemRoot", "SYSTEMROOT", "ProgramFiles", "LOCALAPPDATA", "LD_LIBRARY_PATH", "FONTCONFIG_PATH", "FONTCONFIG_FILE"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}
