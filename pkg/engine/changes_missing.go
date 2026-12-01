// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package engine

import (
	"errors"

	"github.com/gsoultan/hermod"
)

// StatusChangesMissing is the engine status while the source reports that
// changes after the last one read are gone from its log. It contains
// "error", so it alerts and shows as failed, and it is not reset to
// running by a successful ping: the source answering is not the problem.
const StatusChangesMissing = "error:changes_missing"

// reportGap reports err when it is a gap and says whether it was. The read
// loop then waits and asks again, as for any read failure: the source keeps
// returning the gap, without reading on, until a person chooses how to go
// on, which restarts the flow.
func (r *Runner) reportGap(err error) bool {
	var gap *hermod.ChangesMissing
	if !errors.As(err, &gap) {
		return false
	}
	e := r.engine
	if prev := e.changesMissing.Swap(gap); prev == nil || prev.OldestKept != gap.OldestKept {
		e.logger.Error("Changes are missing from the source's log", "workflow_id", e.workflowID, "error", err)
	}
	e.setSourceStatus("error")
	e.setStatus(StatusChangesMissing)
	return true
}
