// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package storage

import (
	"context"
	"time"
)

// FormSubmissionCompleted is the status the form source gives a submission
// once its workflow has acknowledged it. It is the only status retention
// deletes: a pending or processing submission is the only copy of answers
// that have not reached their workflow yet.
const FormSubmissionCompleted = "completed"

// FormSubmissionPurger is implemented by a store that can delete form
// submissions its workflows have finished with.
type FormSubmissionPurger interface {
	// PurgeCompletedFormSubmissions deletes at most limit completed
	// submissions received before the time given, oldest first, and reports
	// how many it deleted. A limit of zero or less deletes nothing.
	PurgeCompletedFormSubmissions(ctx context.Context, before time.Time, limit int) (int64, error)
}
