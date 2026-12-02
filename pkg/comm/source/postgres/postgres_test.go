// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package postgres

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/caduceus/replication"
	"github.com/gsoultan/caduceus/wire"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestPostgresSource_DefaultSlotAndPublication(t *testing.T) {
	tests := []struct {
		name        string
		slot        string
		publication string
		wantSlot    string
		wantPub     string
	}{
		{
			name:        "empty falls back to defaults",
			slot:        "",
			publication: "",
			wantSlot:    defaultSlotName,
			wantPub:     defaultPublicationName,
		},
		{
			name:        "whitespace falls back to defaults",
			slot:        "   ",
			publication: "\t",
			wantSlot:    defaultSlotName,
			wantPub:     defaultPublicationName,
		},
		{
			name:        "user input is preserved",
			slot:        "my_slot",
			publication: "my_pub",
			wantSlot:    "my_slot",
			wantPub:     "my_pub",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewPostgresSource("postgres://user:pass@localhost:5432/db", tt.slot, tt.publication, nil, true, "", 0)
			if s.slotName != tt.wantSlot {
				t.Errorf("slotName = %q, want %q", s.slotName, tt.wantSlot)
			}
			if s.publicationName != tt.wantPub {
				t.Errorf("publicationName = %q, want %q", s.publicationName, tt.wantPub)
			}
		})
	}
}

func TestPostgresSource_CloseUninitializedIsSafeAndIdempotent(t *testing.T) {
	// Lightweight operations (test connection, fetch tables/databases, etc.)
	// open the metadata connection without marking the source initialized.
	// Close must still release the replication connection (and reset state) so
	// repeated requests do not leak connections and take the worker offline. It
	// must also be safe to call multiple times.
	//
	// This used to assert that the metadata pool was cleared too. It no longer
	// is, and the reason the assertion was here does not survive being looked
	// at: the pool belongs to pgxutil.DefaultPooler, which caches it by DSN for
	// the life of the process, and Close deliberately does not close it — so
	// dropping the reference released no connection and prevented no leak. What
	// it did do was write a field that a dozen unlocked readers were reading,
	// which is a data race reachable whenever a workflow stops while an API
	// request is in flight. See the note in Close.
	s := NewPostgresSource("postgres://user:pass@localhost:5432/db", "", "", nil, false, "", 0)

	if err := s.Close(); err != nil {
		t.Fatalf("first Close on uninitialized source: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("second Close on uninitialized source: %v", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.replConn != nil {
		t.Errorf("replication connection not released after Close: got %v", s.replConn)
	}
	if s.initialized {
		t.Error("source still marked initialized after Close")
	}
}

// buildKeepalive constructs a Primary Keepalive Message CopyData payload.
// Layout (after the 'k' byte): ServerWALEnd (8) | ServerTime (8) | ReplyRequested (1).
func buildKeepalive(walEnd replication.LSN, replyRequested bool) []byte {
	data := make([]byte, 1+8+8+1)
	data[0] = replication.PrimaryKeepalive
	binary.BigEndian.PutUint64(data[1:9], uint64(walEnd))
	binary.BigEndian.PutUint64(data[9:17], uint64(time.Now().UnixMicro()))
	if replyRequested {
		data[17] = 1
	}
	return data
}

func TestPostgresSource_HandleCopyData_KeepaliveAdvancesLSN(t *testing.T) {
	tests := []struct {
		name    string
		start   replication.LSN
		walEnd  replication.LSN
		wantLSN replication.LSN
	}{
		{"advances on higher WAL end", 100, 200, 200},
		{"does not regress on lower WAL end", 300, 200, 300},
		{"keeps value on equal WAL end", 150, 150, 150},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := NewPostgresSource("postgres://user:pass@localhost:5432/db", "slot", "pub", nil, true, "", 0)
			s.lastReceivedLSN = tc.start

			// ReplyRequested=false so no replication connection is needed.
			if err := s.handleCopyData(t.Context(), nil, buildKeepalive(tc.walEnd, false)); err != nil {
				t.Fatalf("handleCopyData returned error: %v", err)
			}

			s.mu.Lock()
			got := s.lastReceivedLSN
			s.mu.Unlock()
			if got != tc.wantLSN {
				t.Errorf("lastReceivedLSN = %d, want %d", got, tc.wantLSN)
			}
		})
	}
}

func TestPostgresSource_HandleCopyData_EmptyIsSafe(t *testing.T) {
	s := NewPostgresSource("postgres://user:pass@localhost:5432/db", "slot", "pub", nil, true, "", 0)
	if err := s.handleCopyData(t.Context(), nil, nil); err != nil {
		t.Fatalf("handleCopyData(nil) returned error: %v", err)
	}
}

func TestPostgresSource_HandleReplicationMessage_ErrorResponse(t *testing.T) {
	s := NewPostgresSource("postgres://user:pass@localhost:5432/db", "slot", "pub", nil, true, "", 0)
	body := []byte("SERROR\x00C55000\x00Mboom\x00\x00")
	err := s.handleReplicationMessage(t.Context(), nil, wire.MsgErrorResponse, body)
	if err == nil {
		t.Fatal("expected error for ErrorResponse, got nil")
	}
}

func TestPostgresSource_Dispatch_DeliversMessage(t *testing.T) {
	s := NewPostgresSource("postgres://user:pass@localhost:5432/db", "slot", "pub", nil, true, "", 0)
	msg := s.handleInsert(42, &replication.InsertMessage{})

	if err := s.dispatch(t.Context(), 42, msg); err != nil {
		t.Fatalf("dispatch returned error: %v", err)
	}
	select {
	case got := <-s.msgChan:
		if got != msg {
			t.Errorf("dispatched message mismatch")
		}
	default:
		t.Fatal("expected message on msgChan, found none")
	}
}

func TestPostgresSource_Dispatch_RespectsCancellation(t *testing.T) {
	s := NewPostgresSource("postgres://user:pass@localhost:5432/db", "slot", "pub", nil, true, "", 0)
	// Fill the buffered channel so dispatch must block, then cancel.
	for i := range cap(s.msgChan) {
		s.msgChan <- s.handleInsert(replication.LSN(i), &replication.InsertMessage{})
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := s.dispatch(ctx, 1, s.handleInsert(1, &replication.InsertMessage{}))
	if err == nil {
		t.Fatal("expected context error when channel is full and ctx cancelled")
	}
}

func TestIsSlotActiveError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil error", nil, false},
		{"sqlstate 55006", &wire.Error{Code: "55006", Message: "boom"}, true},
		{"sqlstate 55006 from pgx", &pgconn.PgError{Code: "55006", Message: "boom"}, true},
		{"message is active for pid", errors.New(`replication slot "hermod_slot" is active for PID 1234`), true},
		{"message already active", errors.New("replication slot already active"), true},
		{"unrelated pg error", &wire.Error{Code: "42601", Message: "syntax error"}, false},
		{"unrelated error", errors.New("connection refused"), false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isSlotActiveError(tc.err); got != tc.want {
				t.Errorf("isSlotActiveError(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestPostgresSource_Read(t *testing.T) {
	// Skip test if no postgres is running
	t.Skip("Skipping test that requires a running Postgres instance")
	s := NewPostgresSource("postgres://user:pass@localhost:5432/db", "test_slot", "test_pub", nil, true, "", 0)
	defer s.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	_, err := s.Read(ctx)
	if err != nil {
		t.Fatalf("failed to read from PostgresSource: %v", err)
	}
}

// noopLogger is a minimal hermod.Logger used to exercise the logging path.
type noopLogger struct{}

func (noopLogger) Debug(string, ...any) {}
func (noopLogger) Info(string, ...any)  {}
func (noopLogger) Warn(string, ...any)  {}
func (noopLogger) Error(string, ...any) {}

// TestLogDoesNotDeadlockWhileHoldingMu guards against a regression where log()
// acquired the same non-reentrant mutex (mu) that init(), Close() and every
// *Locked helper already hold when they log. That self-deadlock silently froze
// the streaming goroutine, so the source appeared "online" but never delivered
// CDC changes. log() must use its own lock (logMu) and therefore be safe to
// call while mu is held.
func TestLogDoesNotDeadlockWhileHoldingMu(t *testing.T) {
	s := NewPostgresSource("postgres://localhost/db", "slot", "pub", nil, true, "", 0)
	s.SetLogger(noopLogger{})

	done := make(chan struct{})
	go func() {
		// Reproduce the exact call pattern of init()/Close()/*Locked helpers:
		// hold mu, then log.
		s.mu.Lock()
		s.log("INFO", "logging while holding mu must not deadlock", "k", "v")
		s.mu.Unlock()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("log() deadlocked while mu was held; logging must not acquire mu")
	}
}

func TestPostgresSource_PooledDetection(t *testing.T) {
	direct := NewPostgresSource("postgres://u:p@localhost:5432/db?sslmode=disable", "slot", "pub", nil, true, "", 0)
	if direct.pooled {
		t.Errorf("direct connection should not be detected as pooled")
	}

	pooled := NewPostgresSource("postgres://u:p@localhost:6432/db?pgbouncer=true", "slot", "pub", nil, true, "", 0)
	if !pooled.pooled {
		t.Errorf("pgbouncer connection should be detected as pooled")
	}
}

// A CDC source through PgBouncer used to be refused here before any dial,
// though PgBouncer 1.23 and later pass replication through. It is now tried;
// TestCDCThroughPgBouncerIsTriedNotRefused covers what an older PgBouncer says.
func TestPostgresSource_ReplConnNotRefusedUpFrontWhenPooled(t *testing.T) {
	p := NewPostgresSource("postgres://u:p@localhost:6432/db?pool_mode=transaction", "slot", "pub", nil, true, "", 0)

	p.mu.Lock()
	err := p.ensureReplConnNoLock(context.Background())
	p.mu.Unlock()
	if err == nil {
		t.Fatalf("expected an error: no replication connection has been opened")
	}
	if strings.Contains(err.Error(), "requires a direct") {
		t.Errorf("a pooled connection string is still refused before trying: %v", err)
	}
}

// TestBuildReplicationAppName verifies the application_name is stable, tagged
// and bounded to Postgres' NAMEDATALEN-1 limit so it round-trips through
// pg_stat_activity without truncation breaking the own-orphan equality check.
func TestBuildReplicationAppName(t *testing.T) {
	tests := []struct {
		name   string
		host   string
		slot   string
		assert func(t *testing.T, got string)
	}{
		{
			name: "Prefixed",
			host: "host1",
			slot: "event_slot",
			assert: func(t *testing.T, got string) {
				if !strings.Contains(got, "hermod-cdc-host1-event_slot-") {
					t.Errorf("got %q", got)
				}
			},
		},
		{
			name: "EmptyHostFallsBack",
			host: "  ",
			slot: "s",
			assert: func(t *testing.T, got string) {
				if !strings.Contains(got, "hermod-cdc-unknown-s-") {
					t.Errorf("got %q", got)
				}
			},
		},
		{
			name: "BoundedToNameDataLen",
			host: strings.Repeat("h", 100),
			slot: strings.Repeat("s", 100),
			assert: func(t *testing.T, got string) {
				if len(got) != maxAppNameLen {
					t.Errorf("len = %d; want %d", len(got), maxAppNameLen)
				}
				if !strings.HasPrefix(got, replicationAppNamePrefix) {
					t.Errorf("missing prefix: %q", got)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.assert(t, buildReplicationAppName(tc.host, tc.slot, 1234, "sess"))
		})
	}
}

// Two sources on one slot in one process used to get the same
// application_name once the slot name was long: cutting the name to 63
// characters cut off the PID and session that tell them apart. Each then took
// the other's walsender for its own orphan and terminated it, and the two
// killed each other's stream in a loop. The PID and session must survive the
// cut, so only the host and slot are shortened.
func TestBuildReplicationAppNameKeepsPIDAndSessionWhenCut(t *testing.T) {
	slot := "slot_" + strings.Repeat("s", 60)
	a := buildReplicationAppName("host1", slot, 1234, "sessaaaa")
	b := buildReplicationAppName("host1", slot, 1234, "sessbbbb")
	if a == b {
		t.Fatalf("two sessions on one slot share the name %q", a)
	}
	for _, got := range []string{a, b} {
		if len(got) > maxAppNameLen {
			t.Errorf("len(%q) = %d; want at most %d", got, len(got), maxAppNameLen)
		}
		if !strings.HasSuffix(got, "-1234-sessaaaa") && !strings.HasSuffix(got, "-1234-sessbbbb") {
			t.Errorf("%q lost its PID and session", got)
		}
	}
}

// TestIsOwnOrphanLocked verifies that only a live holder advertising our own
// instance-unique application_name (and not our current connection) is treated
// as reclaimable; a foreign consumer or an empty/mismatched name is never.
func TestIsOwnOrphanLocked(t *testing.T) {
	myHost := hostnameOrUnknown()
	ourAppName := buildReplicationAppName(myHost, "slot", os.Getpid(), "sess")

	tests := []struct {
		name      string
		appName   string
		holderApp string
		want      bool
	}{
		{name: "OwnOrphanMatches", appName: ourAppName, holderApp: ourAppName, want: true},
		{name: "ForeignConsumer", appName: ourAppName, holderApp: "psql", want: false},
		{name: "EmptyHolder", appName: ourAppName, holderApp: "", want: false},
		{name: "NoOwnAppName", appName: "", holderApp: ourAppName, want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := &PostgresSource{appName: tc.appName}
			// replConn is nil here, so the PID guard is skipped: a matching
			// application_name with a different PID is our reclaimable orphan.
			if got := p.isOwnOrphanLocked(12345, tc.holderApp); got != tc.want {
				t.Errorf("isOwnOrphanLocked(%q) = %v; want %v", tc.holderApp, got, tc.want)
			}
		})
	}
}

// TestNewPostgresSource_SetsAppName ensures the constructor tags every source
// with a non-empty, prefixed replication application_name.
func TestNewPostgresSource_SetsAppName(t *testing.T) {
	p := NewPostgresSource("postgres://localhost/db", "event_slot", "pub", nil, true, "", 0)
	if !strings.HasPrefix(p.appName, replicationAppNamePrefix) {
		t.Errorf("appName %q must start with %q", p.appName, replicationAppNamePrefix)
	}
	if !strings.Contains(p.appName, "event_slot") {
		t.Errorf("appName %q should embed the slot name", p.appName)
	}
}
