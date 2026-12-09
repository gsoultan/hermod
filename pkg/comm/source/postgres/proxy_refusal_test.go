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
	"errors"
	"strings"
	"testing"
)

type codedErr struct{ code string }

func (e codedErr) Error() string {
	return "FATAL: replication connections are not enabled on this proxy"
}
func (e codedErr) SQLState() string { return e.code }

// argus-dbproxy refuses a replication connection with 0A000 when its pool has
// no replication connections. The flow showed only the proxy's words, and
// nothing said the fix is one field on the pool.
func TestAProxyRefusingReplicationSaysWhatToChange(t *testing.T) {
	err := explainReplicationRefusal(false, codedErr{"0A000"})
	if !strings.Contains(err.Error(), "Replication connections") || !errors.Is(err, codedErr{"0A000"}) {
		t.Errorf("got %v", err)
	}
	if got := explainReplicationRefusal(false, codedErr{"28P01"}); strings.Contains(got.Error(), "proxy in front") {
		t.Errorf("a password failure was explained as a proxy refusal: %v", got)
	}
}
