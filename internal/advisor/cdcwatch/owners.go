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
	"strings"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/source/oracle"
)

// Located is a source with its connection resolved: the database/sql driver
// and a connection string with secrets filled in. The string never leaves
// this package's callers; only Target's credential-free key does.
type Located struct {
	Source  storage.Source
	Driver  string
	ConnStr string
}

// defaultSlot is the slot a PostgreSQL source streams from when its form
// names none (pkg/comm/source/postgres.defaultSlotName).
const defaultSlot = "hermod_slot"

// holdsPlace reports whether src reads a change log on from a place it saves.
// The rest poll: they hold nothing on the database and have nothing to lose.
func holdsPlace(src storage.Source) bool {
	switch src.Type {
	case "mysql", "mongodb":
		return hermod.SourceUsesCDC(src.Config)
	case "oracle":
		return readsRedo(src)
	default:
		return false
	}
}

// OwnersOf says which Hermod sources use the database at target, and which
// flows read them. Sources that poll hold nothing on the database and are
// left out.
func OwnersOf(target Target, sources []Located, workflows []storage.Workflow) Owners {
	o := Owners{Slots: map[string][]Owner{}, Tables: map[string][]Owner{}, Users: map[string][]Owner{}}
	for _, l := range sources {
		t := TargetOf(l.Driver, l.ConnStr)
		if t.Key != target.Key || !hermod.SourceUsesCDC(l.Source.Config) {
			continue
		}
		uses := usesOf(l.Source, workflows)
		if names, _ := flows(uses); holdsPlace(l.Source) && len(names) > 0 {
			o.Places = append(o.Places, SourcePlace{Name: l.Source.Name, State: l.Source.State, Owners: uses})
		}
		switch l.Source.Type {
		case "postgres":
			slot := strings.TrimSpace(l.Source.Config["slot_name"])
			if slot == "" {
				slot = defaultSlot
			}
			o.Slots[slot] = append(o.Slots[slot], uses...)
		case "mssql":
			for _, table := range strings.Split(l.Source.Config["tables"], ",") {
				if table = strings.ToLower(strings.TrimSpace(table)); table != "" {
					o.Tables[table] = append(o.Tables[table], uses...)
				}
			}
		case "mysql", "mariadb":
			if user := strings.ToLower(t.User); user != "" {
				o.Users[user] = append(o.Users[user], uses...)
			}
		case "oracle":
			if readsRedo(l.Source) {
				o.LogMiner = append(o.LogMiner, uses...)
			}
		}
	}
	return o
}

// readsRedo is whether an Oracle source reads the redo logs with LogMiner.
// The default method polls and needs nothing kept (the factory's reading of
// cdc_method).
func readsRedo(src storage.Source) bool {
	return hermod.SourceUsesCDC(src.Config) && src.Config["cdc_method"] == oracle.CDCMethodLogMiner
}

// usesOf is one Owner per flow that has src as a source node, or a single
// Owner with no flow when none does.
func usesOf(src storage.Source, workflows []storage.Workflow) []Owner {
	var out []Owner
	for _, wf := range workflows {
		for _, n := range wf.Nodes {
			if n.Type == "source" && n.RefID == src.ID {
				out = append(out, Owner{SourceID: src.ID, SourceName: src.Name, WorkflowID: wf.ID, WorkflowName: wf.Name, Active: wf.Active})
				break
			}
		}
	}
	if len(out) == 0 {
		out = []Owner{{SourceID: src.ID, SourceName: src.Name}}
	}
	return out
}
