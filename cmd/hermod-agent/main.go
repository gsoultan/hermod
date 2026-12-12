// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Command hermod-agent runs next to hardware. It finds serial and LAN
// devices, reads the ones claimed in Hermod, keeps every reading in a disk
// spool, and streams the spool to a Hermod server, which acknowledges each
// reading once a workflow has delivered it.
//
// It is deliberately separate from the Hermod server: it imports none of the
// engine, so it stays small enough for a Raspberry Pi. guard_test.go holds it
// to that.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/kardianos/service"

	"github.com/gsoultan/hermod/cmd/hermod-agent/internal/agent"
	"github.com/gsoultan/hermod/cmd/hermod-agent/internal/discover"
	"github.com/gsoultan/hermod/cmd/hermod-agent/internal/spool"
	"github.com/gsoultan/hermod/cmd/hermod-agent/internal/uplink"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// tokenEnv carries the agent token. A flag would show it in the process list.
const tokenEnv = "HERMOD_AGENT_TOKEN" //nolint:gosec // G101: the name of an environment variable, not a credential

// cfSecretEnv carries a Cloudflare Access service token's secret, for the
// same reason.
const cfSecretEnv = "HERMOD_AGENT_CF_ACCESS_CLIENT_SECRET" //nolint:gosec // G101: the name of an environment variable, not a credential

type flags struct {
	server, tokenFile, caFile, dataDir string
	plaintext, showVersion             bool
	// allowUpdate lets the server's offer of a newer release replace this
	// binary.
	allowUpdate bool
	spoolMaxMB  int64
	// compress gzips the stream, for slow or metered links.
	compress bool
	// A Cloudflare Access service token for the tunnel: the id as a flag,
	// the secret from a file or the environment, never a flag.
	cfAccessID, cfAccessSecretFile string
	// service is a -service action: install, uninstall, start, stop,
	// restart or status. Empty runs the agent.
	service string

	// Discovery: mDNS service types (empty turns it off), the opt-in
	// subnets to scan for Modbus, and how often.
	mdnsServices, scanSubnet string
	discoverInterval         time.Duration
	scanPrefixes             []netip.Prefix
}

// defaultMDNSServices are what ESP32 firmware and Modbus gateways announce.
const defaultMDNSServices = "_hermod._tcp,_modbus._tcp"

// minDiscoverInterval keeps discovery from flooding the LAN.
const (
	minDiscoverInterval     = time.Minute
	defaultDiscoverInterval = 5 * time.Minute
)

// mdnsServiceList splits -mdns-services.
func mdnsServiceList(s string) []string {
	var out []string
	for _, e := range strings.Split(s, ",") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}

func parseFlags(args []string, out io.Writer) (flags, error) {
	var f flags
	fs := flag.NewFlagSet("hermod-agent", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.StringVar(&f.server, "server", "", "where Hermod is (required): host:port for its gRPC port, or wss://host[:port] for a WebSocket tunnel to its HTTP port, which also works through Cloudflare Tunnel, reverse proxies and $HTTPS_PROXY")
	fs.StringVar(&f.tokenFile, "token-file", "", "file holding the agent token; otherwise $"+tokenEnv)
	fs.StringVar(&f.caFile, "ca-file", "", "extra CA certificate (PEM) to trust for the server")
	fs.BoolVar(&f.plaintext, "plaintext", false, "connect without TLS; only allowed to localhost")
	fs.StringVar(&f.dataDir, "data-dir", defaultDataDir(runtime.GOOS, os.Getenv), "where the spool and cached settings live")
	fs.Int64Var(&f.spoolMaxMB, "spool-max-mb", 1024, "largest the spool may grow on disk, in MiB")
	fs.BoolVar(&f.compress, "compress", false, "gzip the stream to Hermod: a few times less data on a slow or metered link, for a little CPU")
	fs.StringVar(&f.cfAccessID, "cf-access-client-id", "", "Cloudflare Access service token id, sent with the wss:// tunnel; the secret comes from -cf-access-secret-file or $"+cfSecretEnv)
	fs.StringVar(&f.cfAccessSecretFile, "cf-access-secret-file", "", "file holding the Cloudflare Access service token's secret")
	fs.BoolVar(&f.showVersion, "version", false, "print the version and exit")
	fs.StringVar(&f.service, "service", "", "manage the agent as a system service: "+strings.Join(serviceActions, ", "))
	fs.BoolVar(&f.allowUpdate, "allow-update", false, "install a newer release when Hermod offers one, checked against the release's published checksums, then restart")
	fs.StringVar(&f.mdnsServices, "mdns-services", defaultMDNSServices, "mDNS service types to look for on the LAN, comma-separated; empty turns mDNS discovery off")
	fs.StringVar(&f.scanSubnet, "scan-subnet", "", "IPv4 ranges to scan for Modbus TCP (port 502), comma-separated, at most 4096 addresses; off unless set")
	fs.DurationVar(&f.discoverInterval, "discover-interval", defaultDiscoverInterval, "how often to look for LAN devices; at least 1m")
	if err := fs.Parse(args); err != nil {
		return f, err
	}
	for _, s := range mdnsServiceList(f.mdnsServices) {
		if !strings.HasPrefix(s, "_") || strings.ContainsAny(s, " /") || !strings.HasSuffix(s, "._tcp") && !strings.HasSuffix(s, "._udp") {
			return f, fmt.Errorf("-mdns-services %q: a service type looks like _modbus._tcp", s)
		}
	}
	if f.scanSubnet != "" {
		prefixes, err := discover.ParsePrefixes(f.scanSubnet)
		if err != nil {
			return f, fmt.Errorf("-scan-subnet: %w", err)
		}
		total := 0
		for _, p := range prefixes {
			total += 1 << (32 - p.Bits())
		}
		if total > discover.MaxScanHosts {
			return f, fmt.Errorf("-scan-subnet covers %d addresses; at most %d", total, discover.MaxScanHosts)
		}
		f.scanPrefixes = prefixes
	}
	if f.discoverInterval < minDiscoverInterval {
		return f, fmt.Errorf("-discover-interval must be at least %s", minDiscoverInterval)
	}
	if f.service != "" && !slices.Contains(serviceActions, f.service) {
		return f, fmt.Errorf("-service %q: want one of %s", f.service, strings.Join(serviceActions, ", "))
	}
	// Controlling an installed service needs nothing but its name; installing
	// one and running the agent both need to know where Hermod is.
	needsServer := !f.showVersion && (f.service == "" || f.service == "install")
	if needsServer && f.server == "" {
		return f, errors.New("-server is required")
	}
	if f.spoolMaxMB < 1 {
		return f, errors.New("-spool-max-mb must be at least 1")
	}
	if f.cfAccessSecretFile != "" && f.cfAccessID == "" {
		return f, errors.New("-cf-access-secret-file needs -cf-access-client-id")
	}
	if f.cfAccessID != "" && f.server != "" && !strings.Contains(f.server, "://") {
		return f, errors.New("-cf-access-client-id applies to a wss:// server only: Cloudflare Access does not pass gRPC")
	}
	return f, nil
}

// defaultDataDir is where each platform keeps a system service's state:
// %ProgramData% on Windows, /Library/Application Support on macOS, and
// /var/lib everywhere else (Linux workstations, edge servers, the BSDs).
func defaultDataDir(goos string, getenv func(string) string) string {
	switch goos {
	case "windows":
		pd := getenv("ProgramData")
		if pd == "" {
			pd = `C:\ProgramData`
		}
		return filepath.Join(pd, "hermod-agent")
	case "darwin":
		return "/Library/Application Support/hermod-agent"
	default:
		return "/var/lib/hermod-agent"
	}
}

func readToken(file string) (string, error) {
	return readSecret(file, tokenEnv, "agent token")
}

// readSecret reads a secret from file when one is named, else from the
// environment variable env.
func readSecret(file, env, what string) (string, error) {
	if file != "" {
		b, err := os.ReadFile(file) //nolint:gosec // G304: the operator's own secret file
		if err != nil {
			return "", err
		}
		if t := strings.TrimSpace(string(b)); t != "" {
			return t, nil
		}
		return "", errors.New(file + " is empty")
	}
	if t := strings.TrimSpace(os.Getenv(env)); t != "" {
		return t, nil
	}
	return "", errors.New("no " + what + ": set " + env + " or pass a file")
}

// tunnelHeader is what the WebSocket tunnel's upgrade carries besides the
// handshake: the agent's name, and a Cloudflare Access service token when
// one is configured.
func tunnelHeader(f flags) (http.Header, error) {
	h := http.Header{}
	h.Set("User-Agent", "hermod-agent/"+version)
	if f.cfAccessID == "" {
		return h, nil
	}
	secret, err := readSecret(f.cfAccessSecretFile, cfSecretEnv, "a Cloudflare Access secret")
	if err != nil {
		return nil, err
	}
	h.Set("CF-Access-Client-Id", f.cfAccessID)
	h.Set("CF-Access-Client-Secret", secret)
	return h, nil
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "hermod-agent:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	f, err := parseFlags(args, out)
	if err != nil {
		return err
	}
	if f.showVersion {
		_, err := fmt.Fprintln(out, "hermod-agent", version)
		return err
	}
	if f.service != "" {
		return controlService(f, out)
	}
	token, err := readToken(f.tokenFile)
	if err != nil {
		return err
	}
	header, err := tunnelHeader(f)
	if err != nil {
		return err
	}
	tr, err := uplink.NewTransport(f.server, uplink.TransportOptions{CAFile: f.caFile, Plaintext: f.plaintext, Header: header})
	if err != nil {
		return err
	}
	// Taken now: after an update renames the running binary aside, the
	// operating system would report the old file's new name.
	exe, exeErr := os.Executable()
	interactive := service.Interactive()
	work := func(ctx context.Context, logOut io.Writer) error {
		log := slog.New(slog.NewTextHandler(logOut, nil))
		log.Info("hermod-agent starting", "version", version, "server", f.server, "tunnel", tr.Tunnel,
			"data_dir", f.dataDir, "os", runtime.GOOS, "arch", runtime.GOARCH)
		err := runAgent(ctx, f, token, tr, log)
		if errors.Is(err, agent.ErrRestart) {
			if exeErr != nil {
				return fmt.Errorf("updated, but cannot restart: %w", exeErr)
			}
			return restartSelf(exe, interactive)
		}
		return err
	}
	// Started by systemd, launchd or the Windows Service Control Manager: let
	// the service manager drive the start and the stop.
	if !interactive {
		return runAsService(work)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return work(ctx, os.Stderr)
}

func runAgent(ctx context.Context, f flags, token string, tr uplink.Transport, log *slog.Logger) error {
	return agent.Run(ctx, agent.Options{
		DataDir:   f.dataDir,
		Server:    f.server,
		Target:    tr.Target,
		Authority: tr.Authority,
		Dialer:    tr.Dialer,
		Compress:  f.compress,
		Token:     token,
		Creds:     tr.Creds,
		Version:   version,
		Spool:     spool.Options{MaxBytes: f.spoolMaxMB << 20},
		Log:       log,

		AllowUpdate:      f.allowUpdate,
		MDNSServices:     mdnsServiceList(f.mdnsServices),
		ScanSubnets:      f.scanPrefixes,
		DiscoverInterval: f.discoverInterval,
	})
}

// stderrWriter writes to whatever os.Stderr is when the line is written.
type stderrWriter struct{}

func (stderrWriter) Write(b []byte) (int, error) { return os.Stderr.Write(b) }
