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
	"time"
)

// SourcePlace is a Hermod source a flow reads by change log, and the state it
// saved: where it goes on reading when it starts again. MySQL, MongoDB and
// Oracle keep their log by age or size and not per reader, so while a flow is
// stopped, or falls far behind, the log can move on past that place.
type SourcePlace struct {
	Name   string
	State  map[string]string
	Owners []Owner
}

const (
	// A place is a warning once half of what the log reaches back is used
	// up, and a problem at four fifths: early enough to act over a weekend
	// on a log kept for a week.
	placeWarnUsed = 0.5
	placeErrUsed  = 0.8
	// placeGrace is how far behind a flow may always be. Less is a restart.
	placeGrace = 5 * time.Minute
)

// standing is how a saved place compares with what the log still holds.
type standing struct {
	// lost: the log no longer reaches back to the place.
	lost bool
	// used is the share of the log's reach the place has used up, 0 to 1.
	used float64
	// behind is how long the place has been ageing.
	behind time.Duration
	// left is the time until changes after the place start to go, when the
	// engine gives a way to tell (leftKnown).
	left      time.Duration
	leftKnown bool
	// where says, as sentences, where the place is and what removes it.
	where string
	fix   string
	// caution is what to know before running fix.
	caution string
	facts   []Fact
}

// placeHolder turns a standing into what is shown and alerted on.
func placeHolder(p SourcePlace, s standing) Holder {
	names, running := flows(p.Owners)
	h := Holder{Kind: KindFlowPlace, Name: p.Name, Hermod: true, Owners: p.Owners, HeldBytes: -1, UnreadSeconds: -1,
		LeftSeconds: -1, State: StateIdle, Status: StatusOK, Facts: s.facts}
	if running {
		h.State = StateReading
	}
	who := joinNames(names)
	are := "is"
	if len(names) > 1 {
		are = "are"
	}
	if s.lost {
		h.State, h.Status = StateLost, StatusErr
		// No alert: the flow itself stops with "Changes missing" and raises
		// one, and a flow nobody means to start again should not sit on Home
		// for good.
		h.Reason = s.where + " When " + who + " next " + verb(names, "starts", "start") + ", it stops with Changes missing, and you choose to re-read the tables or to go on without those changes."
		h.Fix, h.Caution = s.fix, s.caution
		return h
	}
	if s.leftKnown {
		h.LeftSeconds = max(s.left, 0).Seconds()
	}
	if s.behind < placeGrace || s.used < placeWarnUsed {
		h.Reason = "The change log still holds everything " + who + " " + verb(names, "has", "have") + " not read."
		if s.where != "" {
			h.Reason += " " + s.where
		}
		return h
	}
	h.State, h.Status, h.Alert = StateAtRisk, StatusWarn, true
	if s.used >= placeErrUsed {
		h.Status = StatusErr
	}
	if running {
		h.Reason = who + " " + are + " running but behind. " + s.where + " Find what holds it up, or keep the change log longer. Once they are gone, you have to re-read the tables to get them back."
	} else {
		h.Reason = who + " " + are + " not running. " + s.where + " Start it to read them in time, or keep the change log longer. Once they are gone, you have to re-read the tables to get them back."
	}
	h.Fix, h.Caution = s.fix, s.caution
	return h
}

func verb(names []string, one, many string) string {
	if len(names) > 1 {
		return many
	}
	return one
}

// whenText says when a span from now runs out.
func whenText(left time.Duration) string {
	if left <= 0 {
		return "at any moment"
	}
	return "in about " + durationText(left)
}
