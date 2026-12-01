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
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/gsoultan/hermod/internal/storage"
)

const workflowErrorsCollection = "workflow_errors"

var _ storage.WorkflowErrorStore = (*mongoStorage)(nil)

// workflowErrorDoc is the stored problem; _id is its id.
type workflowErrorDoc struct {
	ID            string    `bson:"_id"`
	VHost         string    `bson:"vhost"`
	WorkflowID    string    `bson:"workflow_id"`
	NodeID        string    `bson:"node_id,omitempty"`
	SinkID        string    `bson:"sink_id,omitempty"`
	Kind          string    `bson:"kind"`
	CauseKey      string    `bson:"cause_key"`
	Headline      string    `bson:"headline"`
	Error         string    `bson:"error"`
	Diagnosis     string    `bson:"diagnosis,omitempty"`
	Count         int64     `bson:"failure_count"`
	FirstFailedAt time.Time `bson:"first_failed_at"`
	LastFailedAt  time.Time `bson:"last_failed_at"`
	LastMessageID string    `bson:"last_message_id,omitempty"`
	DeadLettered  bool      `bson:"dead_lettered"`
	Traced        bool      `bson:"traced"`
	FixedAt       time.Time `bson:"fixed_at,omitempty"`
	FixedBy       string    `bson:"fixed_by,omitempty"`
}

func (d workflowErrorDoc) workflowError() storage.WorkflowError {
	e := storage.WorkflowError(d)
	e.FirstFailedAt, e.LastFailedAt = e.FirstFailedAt.UTC(), e.LastFailedAt.UTC()
	if !e.FixedAt.IsZero() {
		e.FixedAt = e.FixedAt.UTC()
	}
	return e
}

// AddWorkflowErrors merges each problem into its document and writes it
// whole. A problem has one writer (the engine running its workflow), so the
// read and the write do not race in practice.
func (s *mongoStorage) AddWorkflowErrors(ctx context.Context, errs []storage.WorkflowError) error {
	var all []error
	for _, add := range errs {
		cur, err := s.GetWorkflowError(ctx, add.ID)
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			all = append(all, err)
			continue
		}
		row := storage.MergeWorkflowError(cur, add)
		_, err = s.db.Collection(workflowErrorsCollection).ReplaceOne(ctx, bson.M{"_id": row.ID},
			workflowErrorDoc(row), options.Replace().SetUpsert(true))
		if err != nil {
			all = append(all, fmt.Errorf("saving workflow error %s: %w", row.ID, err))
		}
	}
	return errors.Join(all...)
}

func (s *mongoStorage) GetWorkflowError(ctx context.Context, id string) (storage.WorkflowError, error) {
	var d workflowErrorDoc
	err := s.db.Collection(workflowErrorsCollection).FindOne(ctx, bson.M{"_id": id}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return storage.WorkflowError{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.WorkflowError{}, fmt.Errorf("reading workflow error %s: %w", id, err)
	}
	return d.workflowError(), nil
}

func (s *mongoStorage) ListWorkflowErrors(ctx context.Context, f storage.WorkflowErrorFilter) ([]storage.WorkflowError, error) {
	q := bson.M{}
	if vhosts := storage.WithSharedVHosts(f.VHosts); vhosts != nil {
		q["vhost"] = bson.M{"$in": vhosts}
	}
	if f.Open {
		q["fixed_at"] = bson.M{"$exists": false}
	}
	if !f.Since.IsZero() {
		q["last_failed_at"] = bson.M{"$gte": f.Since.UTC()}
	}
	if f.WorkflowID != "" {
		q["workflow_id"] = f.WorkflowID
	}
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	cur, err := s.db.Collection(workflowErrorsCollection).Find(ctx, q,
		options.Find().SetSort(bson.D{{Key: "last_failed_at", Value: -1}, {Key: "_id", Value: 1}}).SetLimit(int64(limit)))
	if err != nil {
		return nil, fmt.Errorf("listing workflow errors: %w", err)
	}
	var docs []workflowErrorDoc
	if err := cur.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("listing workflow errors: %w", err)
	}
	out := make([]storage.WorkflowError, 0, len(docs))
	for _, d := range docs {
		out = append(out, d.workflowError())
	}
	return out, nil
}

func (s *mongoStorage) FixWorkflowError(ctx context.Context, id, by string, at time.Time) error {
	res, err := s.db.Collection(workflowErrorsCollection).UpdateOne(ctx, bson.M{"_id": id},
		bson.M{"$set": bson.M{"fixed_at": at.UTC(), "fixed_by": by}})
	if err != nil {
		return fmt.Errorf("marking workflow error %s fixed: %w", id, err)
	}
	if res.MatchedCount == 0 {
		return storage.ErrNotFound
	}
	return nil
}

func (s *mongoStorage) PurgeWorkflowErrors(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := s.db.Collection(workflowErrorsCollection).DeleteMany(ctx, bson.M{"last_failed_at": bson.M{"$lt": cutoff.UTC()}})
	if err != nil {
		return 0, fmt.Errorf("purging workflow errors: %w", err)
	}
	return res.DeletedCount, nil
}
