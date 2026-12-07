// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package vhostmove

import (
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
)

// The Connections page counted a connection's users among the flows of the
// vhost it was showing. A connection shared with a flow in another vhost
// looked unused, and a CDC source could be deleted from under that flow.
func TestUsageCountsFlowsInEveryVHost(t *testing.T) {
	st := newFakeStore()
	st.addSource(storage.Source{ID: "cdc", Name: "Academic Postgres", Type: "postgres", VHost: "academic"})
	st.addSource(storage.Source{ID: "db", Name: "db", Type: "mysql", VHost: "academic"})
	st.addSource(storage.Source{ID: "batch", Name: "batch", Type: "batch_sql", VHost: "register", Config: map[string]string{"source_id": "db"}})
	st.addSource(storage.Source{ID: "secret", Name: "Payroll", Type: "mysql", VHost: "hr"})
	st.addSink(storage.Sink{ID: "out", Name: "out", Type: "http", VHost: "register"})
	st.addWorkflow(flow("grades", "academic", srcNode("g", "cdc")))
	st.addWorkflow(flow("enroll", "register", srcNode("e1", "cdc"), sinkNode("e2", "out"), srcNode("e3", "batch")))
	st.addWorkflow(flow("pay", "hr", srcNode("p", "secret"), lookupNode("p2", "cdc")))

	visible := func(v string) bool { return v == "academic" || v == "register" }
	u, err := ConnectionUsage(t.Context(), st, "register", visible)
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Sources["cdc"]; got.Total != 3 || got.OtherVHosts != 2 {
		t.Errorf("cdc = %+v, want used by 3 flows, 2 of them outside academic", got)
	}
	if got := u.Sources["db"]; got.Total != 1 || got.OtherVHosts != 1 {
		t.Errorf("db, used through register's batch source = %+v", got)
	}
	if _, ok := u.Sources["secret"]; ok {
		t.Error("a connection in a vhost the caller cannot use was counted")
	}
	if got := u.Sinks["out"]; got.Total != 1 || got.OtherVHosts != 0 {
		t.Errorf("out = %+v", got)
	}
	var foreign []string
	for _, f := range u.Foreign {
		foreign = append(foreign, f.Kind+":"+f.ID+"@"+f.VHost)
	}
	if len(foreign) != 2 || foreign[0] != "source:cdc@academic" || foreign[1] != "source:db@academic" {
		t.Errorf("connections register's flows use from other vhosts = %v", foreign)
	}
}

func TestUsageForEveryVHostListsNothingForeign(t *testing.T) {
	st := newFakeStore()
	st.addSource(storage.Source{ID: "s", Name: "s", Type: "http", VHost: "a"})
	st.addWorkflow(flow("w", "b", srcNode("n", "s")))
	u, err := ConnectionUsage(t.Context(), st, "all", func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	if u.Sources["s"].Total != 1 || len(u.Foreign) != 0 {
		t.Errorf("usage = %+v", u)
	}
}
