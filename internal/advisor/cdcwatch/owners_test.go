// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package cdcwatch

import (
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
)

func located(src storage.Source, conn string) Located {
	return Located{Source: src, Driver: map[string]string{"postgres": "pgx", "mssql": "sqlserver", "mysql": "mysql", "mariadb": "mysql"}[src.Type], ConnStr: conn}
}

// Which Hermod sources use a database, and through what: the slot a
// PostgreSQL source streams from (its own or the default "hermod_slot"),
// the tables a SQL Server source captures, the login a MySQL source reads
// the binlog as. Sources on other databases do not count.
func TestOwnersOf(t *testing.T) {
	pgA := located(storage.Source{ID: "a", Name: "orders-db", Type: "postgres", Config: map[string]string{"slot_name": "orders_slot"}}, "postgres://u:p@db:5432/orders")
	pgB := located(storage.Source{ID: "b", Name: "orders-db-2", Type: "postgres"}, "host=db port=5432 dbname=orders user=x")
	pgOther := located(storage.Source{ID: "c", Name: "billing", Type: "postgres", Config: map[string]string{"slot_name": "billing_slot"}}, "postgres://u:p@db:5432/billing")
	pgPolling := located(storage.Source{ID: "d", Name: "poll", Type: "postgres", Config: map[string]string{"use_cdc": "false", "slot_name": "nope"}}, "postgres://u:p@db:5432/orders")
	ms := located(storage.Source{ID: "m", Name: "sales", Type: "mssql", Config: map[string]string{"tables": "dbo.Orders, invoices"}}, "sqlserver://sa:p@sql:1433?database=sales")
	my := located(storage.Source{ID: "y", Name: "shop", Type: "mysql"}, "Hermod:pw@tcp(shop:3306)/shop")
	all := []Located{pgA, pgB, pgOther, pgPolling, ms, my}
	wfs := []storage.Workflow{
		{ID: "w1", Name: "Orders", Active: true, Nodes: []storage.WorkflowNode{{Type: "source", RefID: "a"}}},
		{ID: "w2", Name: "Shop", Nodes: []storage.WorkflowNode{{Type: "source", RefID: "y"}}},
	}

	pg := OwnersOf(TargetOf("pgx", pgA.ConnStr), all, wfs)
	if got := pg.Slots["orders_slot"]; len(got) != 1 || got[0].WorkflowName != "Orders" || !got[0].Active {
		t.Errorf("orders_slot owners %+v", got)
	}
	if got := pg.Slots["hermod_slot"]; len(got) != 1 || got[0].SourceID != "b" || got[0].WorkflowID != "" {
		t.Errorf("a source with no slot name streams from hermod_slot, and no flow uses it: %+v", got)
	}
	if _, ok := pg.Slots["billing_slot"]; ok {
		t.Error("a source on another database was counted")
	}
	if _, ok := pg.Slots["nope"]; ok {
		t.Error("a polling source holds no slot")
	}

	mso := OwnersOf(TargetOf("sqlserver", ms.ConnStr), all, wfs)
	if len(mso.Tables["dbo.orders"]) != 1 || len(mso.Tables["invoices"]) != 1 {
		t.Errorf("tables %+v", mso.Tables)
	}

	myo := OwnersOf(TargetOf("mysql", my.ConnStr), all, wfs)
	if got := myo.Users["hermod"]; len(got) != 1 || got[0].WorkflowName != "Shop" || got[0].Active {
		t.Errorf("users %+v", myo.Users)
	}
}
