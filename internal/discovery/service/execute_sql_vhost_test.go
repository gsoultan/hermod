// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package service

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	"github.com/gsoultan/hermod/internal/factory"
)

// vhostCreator records the vhost every GetDB is asked for.
type vhostCreator struct {
	dbCreator
	vhosts []string
}

func (v *vhostCreator) GetDB(_ context.Context, _ string, vhost string, _ map[string]string) (*sql.DB, error) {
	v.vhosts = append(v.vhosts, vhost)
	return v.db, nil
}

// The SQL builder's Run in an Execute SQL node failed with "unresolved
// reference(s): secret ..." for a connection whose host, user and password are
// secrets of its vhost: the request carried the vhost, and the paths that open
// the database themselves -- a statement that may write, and a query bound to
// the message's values -- dropped it, so the secrets were looked up as global
// ones. Every one of those paths must open the database in the connection's
// vhost.
func TestExecuteSQLOpensTheDatabaseInTheConnectionsVHost(t *testing.T) {
	tests := []struct {
		name string
		run  func(svc *DiscoveryService) error
	}{
		{"a source statement that writes", func(svc *DiscoveryService) error {
			_, err := svc.ExecuteSQL(t.Context(),
				factory.SourceConfig{Type: "sqlite", VHost: "athena", Config: map[string]string{"path": "{{secret.DB}}"}},
				`INSERT INTO orders (code) VALUES ('C-1') RETURNING id`, map[string]any{"code": "C-1"})
			return err
		}},
		{"a source query bound to the message", func(svc *DiscoveryService) error {
			_, err := svc.ExecuteSQL(t.Context(),
				factory.SourceConfig{Type: "sqlite", VHost: "athena", Config: map[string]string{"path": "{{secret.DB}}"}},
				`SELECT * FROM orders WHERE code = {{.code}}`, map[string]any{"code": "C-1"})
			return err
		}},
		{"a sink statement that writes", func(svc *DiscoveryService) error {
			_, err := svc.ExecuteSinkSQL(t.Context(),
				factory.SinkConfig{Type: "sqlite", VHost: "athena", Config: map[string]string{"path": "{{secret.DB}}"}},
				`INSERT INTO orders (code) VALUES ('C-1') RETURNING id`, map[string]any{"code": "C-1"})
			return err
		}},
		{"a sink query bound to the message", func(svc *DiscoveryService) error {
			_, err := svc.ExecuteSinkSQL(t.Context(),
				factory.SinkConfig{Type: "sqlite", VHost: "athena", Config: map[string]string{"path": "{{secret.DB}}"}},
				`SELECT * FROM orders WHERE code = {{.code}}`, map[string]any{"code": "C-1"})
			return err
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			creator := &vhostCreator{dbCreator: dbCreator{
				fakeCreator: fakeCreator{src: &executorSource{t: t}},
				db:          newDiscoveryOrdersDB(t),
			}}
			if err := tc.run(NewDiscoveryService(creator)); err != nil {
				t.Fatalf("run: %v", err)
			}
			if len(creator.vhosts) == 0 {
				t.Fatal("the database was never opened")
			}
			if i := slices.IndexFunc(creator.vhosts, func(v string) bool { return v != "athena" }); i >= 0 {
				t.Errorf("the database was opened in vhost %q, want the connection's vhost %q", creator.vhosts[i], "athena")
			}
		})
	}
}
