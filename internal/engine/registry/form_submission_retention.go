// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package registry

import (
	"context"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
)

// defaultFormSubmissionRetentionDays is how long a completed form submission
// is kept when the administrator has not chosen.
const defaultFormSubmissionRetentionDays = 30

// One batch deletes at most formSubmissionPurgeBatch submissions, and one
// sweep at most formSubmissionPurgeMaxBatches batches. A submission carries
// its uploaded files inline, up to 10 MB each, so a large batch is a large
// transaction; a backlog past one sweep's share is finished by the next ones.
const (
	formSubmissionPurgeBatch      = 100
	formSubmissionPurgeMaxBatches = 500
)

// formSubmissionRetentionDays is the "Form Submission Retention (Days)" chosen
// in Settings > Platform. 0 keeps submissions forever.
func formSubmissionRetentionDays(ctx context.Context, store storage.Storage) int {
	return platformRetentionDays(ctx, store, "form_submission_retention_days", defaultFormSubmissionRetentionDays)
}

// purgeFormSubmissions deletes completed form submissions older than the
// retention.
//
// Every answer a form receives is saved in form_submissions, uploaded files
// included as base64, and the form source only marks a row completed once its
// workflow has acknowledged it. Nothing deleted one, so the platform database
// kept every uploaded file for good. A submission in any other status is the
// only copy of answers that have not reached their workflow yet, so it stays
// whatever its age.
func (r *Registry) purgeFormSubmissions(ctx context.Context, store storage.Storage) {
	purger, ok := store.(storage.FormSubmissionPurger)
	if !ok {
		return
	}
	days := formSubmissionRetentionDays(ctx, store)
	if days == 0 {
		return
	}
	before := time.Now().AddDate(0, 0, -days)

	var deleted int64
	for range formSubmissionPurgeMaxBatches {
		if ctx.Err() != nil {
			break
		}
		n, err := purger.PurgeCompletedFormSubmissions(ctx, before, formSubmissionPurgeBatch)
		deleted += n
		if err != nil {
			r.logger.Error("Registry: purging completed form submissions failed", "deleted", deleted, "error", err)
			break
		}
		if n < formSubmissionPurgeBatch {
			break
		}
	}
	if deleted > 0 {
		r.logger.Info("Registry: purged completed form submissions", "deleted", deleted, "retention_days", days)
	}
}
