// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package preflight

import (
	"fmt"
	"strings"
)

// msFacts is what a SQL Server database says about its readiness.
type msFacts struct {
	DatabaseCDC bool
	// Agent is the SQL Server Agent's status_desc, empty when unknown.
	Agent string
	// NoAgent is Azure SQL Database, which captures without one.
	NoAgent bool
	Tables  []msTable
}

type msTable struct {
	Schema, Name string
	Exists       bool
	Tracked      bool
	// Uncaptured are columns added after the capture instance was made.
	Uncaptured []string
}

func (t msTable) label() string { return t.Schema + "." + t.Name }

func assessSQLServer(f msFacts) Report {
	r := Report{Engine: "sqlserver"}
	if f.DatabaseCDC {
		r.add(OK, "Change capture is on for this database", "", "")
	} else {
		r.add(Err, "Change capture is off for this database", "It has to be turned on for the database, then for each table.",
			"EXEC sys.sp_cdc_enable_db;")
	}
	switch {
	case f.NoAgent:
		r.add(OK, "Capture runs without SQL Server Agent", "Azure SQL Database schedules it itself.", "")
	case f.Agent == "Running":
		r.add(OK, "SQL Server Agent is running", "", "")
	case f.Agent == "":
		r.add(Warn, "Could not tell whether SQL Server Agent is running",
			"The capture and cleanup jobs run on it. Reading its state needs VIEW SERVER STATE.", "")
	default:
		r.add(Err, "SQL Server Agent is "+f.Agent, "The capture job runs on it, so no change is recorded while it is not running.",
			"Start the SQL Server Agent service, and set it to start automatically.")
	}
	for _, t := range f.Tables {
		assessMsTable(&r, t)
	}
	return r
}

func assessMsTable(r *Report, t msTable) {
	switch {
	case !t.Exists:
		r.add(Err, t.label()+" does not exist", "Check the name and schema in the table list.", "")
	case !t.Tracked:
		r.add(Err, t.label()+" is not captured", "SQL Server records changes only for tables change capture is turned on for.",
			fmt.Sprintf("EXEC sys.sp_cdc_enable_table @source_schema = N'%s', @source_name = N'%s', @role_name = NULL;",
				strings.ReplaceAll(t.Schema, "'", "''"), strings.ReplaceAll(t.Name, "'", "''")))
	case len(t.Uncaptured) > 0:
		r.add(Warn, t.label()+" has columns change capture does not see",
			"Added after its capture instance was made: "+strings.Join(t.Uncaptured, ", ")+". They never arrive. Make a second capture instance, which includes them; once the flow has read past the moment it was made, drop the old instance with sys.sp_cdc_disable_table and restart the flow so it reads the new one.",
			fmt.Sprintf("EXEC sys.sp_cdc_enable_table @source_schema = N'%s', @source_name = N'%s', @role_name = NULL, @capture_instance = N'%s_%s_v2';",
				strings.ReplaceAll(t.Schema, "'", "''"), strings.ReplaceAll(t.Name, "'", "''"),
				strings.ReplaceAll(t.Schema, "'", "''"), strings.ReplaceAll(t.Name, "'", "''")))
	default:
		r.add(OK, t.label()+" is captured", "", "")
	}
}
