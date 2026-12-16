// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mongodb

import (
	"context"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// PurgeCompletedFormSubmissions implements storage.FormSubmissionPurger.
// DeleteMany takes no limit, so the batch is found first and deleted by _id;
// the status is checked again so a row cannot be taken by a race it lost.
func (s *mongoStorage) PurgeCompletedFormSubmissions(ctx context.Context, before time.Time, limit int) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	coll := s.db.Collection("form_submissions")
	filter := bson.M{"status": storage.FormSubmissionCompleted, "timestamp": bson.M{"$lt": before}}
	cursor, err := coll.Find(ctx, filter, options.Find().
		SetSort(bson.D{{Key: "timestamp", Value: 1}}).
		SetLimit(int64(limit)).
		SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return 0, err
	}
	var batch []struct {
		ID any `bson:"_id"`
	}
	if err := cursor.All(ctx, &batch); err != nil {
		return 0, err
	}
	if len(batch) == 0 {
		return 0, nil
	}
	ids := make([]any, len(batch))
	for i, row := range batch {
		ids[i] = row.ID
	}
	res, err := coll.DeleteMany(ctx, bson.M{"_id": bson.M{"$in": ids}, "status": storage.FormSubmissionCompleted})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}

var _ storage.FormSubmissionPurger = (*mongoStorage)(nil)
