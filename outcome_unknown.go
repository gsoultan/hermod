// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package hermod

import "errors"

// ErrOutcomeUnknown marks a send that may have reached its destination: the
// request went out and no answer came back. Sending it again could deliver it
// twice, so the retry layers stop on it (it is also ErrPermanent) and a step
// that continues after the write takes its Failed output with error_code
// "unknown".
var ErrOutcomeUnknown = errors.New("the send may have been delivered: it went out and no answer came back")

// OutcomeUnknown marks err as ErrOutcomeUnknown, and so as ErrPermanent.
func OutcomeUnknown(err error) error {
	if err == nil {
		return nil
	}
	return errors.Join(ErrOutcomeUnknown, ErrPermanent, err)
}
