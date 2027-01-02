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
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/internal/storage/configsecrets"
	"github.com/gsoultan/hermod/internal/storage/nodeclean"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type mongoStorage struct {
	client *mongo.Client
	db     *mongo.Database
}

func NewMongoStorage(client *mongo.Client, dbName string) storage.Storage {
	return &mongoStorage{
		client: client,
		db:     client.Database(dbName),
	}
}

// searchAcross builds a case-insensitive substring match over the given fields.
//
// filter.Search arrives from the search box on a list screen. It was placed
// directly into $regex, which meant the server compiled it as a regular
// expression rather than looking for it as text, and gave anyone who can search
// a list three things they should not have:
//
//   - "." matched every character, so a one-character search returned the whole
//     collection — every source, sink, user or audit entry the filter covers.
//   - "[" was a syntax error, so a character typed into a search box came back
//     as a failed request rather than as no results.
//   - a nested quantifier such as "(a+)+$" was evaluated against every document,
//     which is paid for in database CPU by whoever typed it. This is the control
//     plane: leases and scheduling share that server.
//
// The SQL backend binds the same string as a parameter to LIKE, where it is
// text. QuoteMeta makes this backend agree, and makes a name that genuinely
// contains regex syntax findable by typing it.
//
// Fields are the shared storage.*SearchFields lists, named as the SQL column.
// Every collection here stores the identity field as _id, so the rename happens
// on the way past rather than at each of the eight call sites — one of which
// would eventually be the one that forgets.
func searchAcross(search string, fields ...string) []bson.M {
	pattern := bson.M{"$regex": regexp.QuoteMeta(search), "$options": "i"}
	or := make([]bson.M, 0, len(fields))
	for _, f := range fields {
		if f == "id" {
			f = "_id"
		}
		or = append(or, bson.M{f: pattern})
	}
	return or
}

func (s *mongoStorage) ListApprovals(ctx context.Context, filter storage.ApprovalFilter) ([]storage.Approval, int, error) {
	coll := s.db.Collection("approvals")
	q := bson.M{}
	if filter.WorkflowID != "" {
		q["workflow_id"] = filter.WorkflowID
	}
	if filter.Status != "" {
		q["status"] = filter.Status
	}
	if filter.VHosts != nil {
		ids, err := s.workflowIDsInVHosts(ctx, filter.VHosts)
		if err != nil {
			return nil, 0, err
		}
		if filter.WorkflowID != "" {
			q["workflow_id"] = bson.M{"$eq": filter.WorkflowID, "$in": ids}
		} else {
			q["workflow_id"] = bson.M{"$in": ids}
		}
	}
	total64, err := coll.CountDocuments(ctx, q)
	if err != nil {
		return nil, 0, err
	}
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}})
	if filter.Limit > 0 {
		opts.SetLimit(int64(filter.Limit)).SetSkip(int64(max(filter.Page-1, 0) * filter.Limit))
	}
	cur, err := coll.Find(ctx, q, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	var apps []storage.Approval
	for cur.Next(ctx) {
		var a storage.Approval
		if err := cur.Decode(&a); err != nil {
			return nil, 0, err
		}
		apps = append(apps, a)
	}
	return apps, int(total64), nil
}

func (s *mongoStorage) CreateApproval(ctx context.Context, app storage.Approval) error {
	if app.ID == "" {
		app.ID = uuid.New().String()
	}
	_, err := s.db.Collection("approvals").InsertOne(ctx, app)
	return err
}

func (s *mongoStorage) GetApproval(ctx context.Context, id string) (storage.Approval, error) {
	var a storage.Approval
	err := s.db.Collection("approvals").FindOne(ctx, bson.M{"id": id}).Decode(&a)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return a, storage.ErrNotFound
	}
	return a, err
}

// workflowIDsInVHosts lists the workflows in these vhosts or in the shared
// default vhost, which every user may access.
func (s *mongoStorage) workflowIDsInVHosts(ctx context.Context, vhosts []string) (bson.A, error) {
	names := bson.A{}
	for _, v := range append(append([]string{}, storage.SharedVHosts...), vhosts...) {
		names = append(names, v)
	}
	filter := bson.M{"$or": bson.A{
		bson.M{"vhost": bson.M{"$in": names}},
		bson.M{"vhost": bson.M{"$exists": false}},
		bson.M{"vhost": nil},
	}}
	var ids bson.A
	if err := s.db.Collection("workflows").Distinct(ctx, "_id", filter).Decode(&ids); err != nil {
		return nil, err
	}
	if ids == nil {
		ids = bson.A{}
	}
	return ids, nil
}

func (s *mongoStorage) UpdateApprovalStatus(ctx context.Context, id string, status string, processedBy string, notes string, formData map[string]any) error {
	upd := bson.M{
		"$set": bson.M{
			"status":       status,
			"processed_at": time.Now(),
			"processed_by": processedBy,
			"notes":        notes,
			"form_data":    formData,
		},
	}
	// Only a pending approval matches, so of two decisions that arrive
	// together exactly one wins and resumes the workflow.
	filter := bson.M{"id": id, "status": bson.M{"$in": bson.A{"pending", "", nil}}}
	res, err := s.db.Collection("approvals").UpdateOne(ctx, filter, upd)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		if _, err := s.GetApproval(ctx, id); err != nil {
			return err
		}
		return storage.ErrApprovalDecided
	}
	return nil
}

func (s *mongoStorage) CreateSuspendedMessage(ctx context.Context, m storage.SuspendedMessage) error {
	_, err := s.db.Collection("suspended_messages").InsertOne(ctx, m)
	return err
}

func (s *mongoStorage) ListSuspendedMessages(ctx context.Context, workflowID string, before time.Time) ([]storage.SuspendedMessage, error) {
	filter := bson.M{"resume_at": bson.M{"$lte": before}}
	if workflowID != "" {
		filter["workflow_id"] = workflowID
	}
	cursor, err := s.db.Collection("suspended_messages").Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	var results []storage.SuspendedMessage
	if err := cursor.All(ctx, &results); err != nil {
		return nil, err
	}
	return results, nil
}

func (s *mongoStorage) DeleteSuspendedMessage(ctx context.Context, id string) error {
	_, err := s.db.Collection("suspended_messages").DeleteOne(ctx, bson.M{"id": id})
	return err
}

func (s *mongoStorage) DeleteApproval(ctx context.Context, id string) error {
	res, err := s.db.Collection("approvals").DeleteOne(ctx, bson.M{"id": id})
	if err != nil {
		return err
	}
	if res.DeletedCount == 0 {
		return storage.ErrNotFound
	}
	return nil
}

func (s *mongoStorage) Ping(ctx context.Context) error {
	return s.client.Ping(ctx, nil)
}

func (s *mongoStorage) Init(ctx context.Context) error {
	// Create indexes
	collections := []string{"sources", "sinks", "users", "vhosts", "workflows", "workers", "logs", "settings", "audit_logs", "webhook_requests", "schemas", "message_traces", "workflow_versions", "ml_prediction_logs", mlJobsCollection, mlJobResultsCollection, mlBlobsCollection, deadLettersCollection, "suspended_messages", "form_submissions"}

	for _, collName := range collections {
		coll := s.db.Collection(collName)

		// All collections have an ID index (default _id), but we might want to ensure other indexes
		var indexModels []mongo.IndexModel

		switch collName {
		case "message_traces":
			indexModels = append(indexModels, mongo.IndexModel{
				Keys: bson.D{{Key: "workflow_id", Value: 1}, {Key: "message_id", Value: 1}},
			})
			indexModels = append(indexModels, mongo.IndexModel{
				Keys: bson.D{{Key: "created_at", Value: -1}},
			})
		case "ml_prediction_logs":
			// A model's log is read newest first and purged by age.
			indexModels = append(indexModels, mongo.IndexModel{
				Keys: bson.D{{Key: "vhost", Value: 1}, {Key: "model", Value: 1}, {Key: "timestamp", Value: -1}},
			})
		case mlJobsCollection:
			// A vhost's jobs are listed newest first; runners look for
			// claimable jobs and due callbacks oldest first; the purge goes
			// by age.
			indexModels = append(indexModels,
				mongo.IndexModel{Keys: bson.D{{Key: "vhost", Value: 1}, {Key: "created_at", Value: -1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "status", Value: 1}, {Key: "created_at", Value: 1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "callback_status", Value: 1}, {Key: "callback_next_at", Value: 1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "expires_at", Value: 1}}},
			)
		case deadLettersCollection:
			// A vhost's dead letters and one workflow's are listed newest
			// first; the purge goes by age.
			indexModels = append(indexModels,
				mongo.IndexModel{Keys: bson.D{{Key: "vhost", Value: 1}, {Key: "failed_at", Value: -1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "workflow_id", Value: 1}, {Key: "failed_at", Value: -1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "failed_at", Value: 1}}},
			)
		case mlBlobsCollection:
			// Blobs are found by vhost and key prefix, a blob's chunks by
			// its key and write.
			indexModels = append(indexModels,
				mongo.IndexModel{Keys: bson.D{{Key: "vhost", Value: 1}, {Key: "key", Value: 1}, {Key: "gen", Value: 1}, {Key: "chunk", Value: 1}}},
			)
		case mlJobResultsCollection:
			indexModels = append(indexModels,
				mongo.IndexModel{Keys: bson.D{{Key: "vhost", Value: 1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "expires_at", Value: 1}}},
			)
		case "workflow_versions":
			indexModels = append(indexModels, mongo.IndexModel{
				Keys:    bson.D{{Key: "workflow_id", Value: 1}, {Key: "version", Value: -1}},
				Options: options.Index().SetUnique(true),
			})
		case "schemas":
			indexModels = append(indexModels, mongo.IndexModel{
				Keys:    bson.D{{Key: "name", Value: 1}, {Key: "version", Value: 1}},
				Options: options.Index().SetUnique(true),
			})
		case "sources", "sinks":
			indexModels = append(indexModels,
				mongo.IndexModel{
					Keys:    bson.D{{Key: "name", Value: 1}},
					Options: options.Index().SetUnique(true),
				},
				mongo.IndexModel{Keys: bson.D{{Key: "worker_id", Value: 1}, {Key: "active", Value: 1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "workspace_id", Value: 1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "vhost", Value: 1}}},
			)
		case "users":
			indexModels = append(indexModels, mongo.IndexModel{
				Keys:    bson.D{{Key: "username", Value: 1}},
				Options: options.Index().SetUnique(true),
			})
		case "vhosts":
			indexModels = append(indexModels, mongo.IndexModel{
				Keys:    bson.D{{Key: "name", Value: 1}},
				Options: options.Index().SetUnique(true),
			})
		case "logs":
			indexModels = append(indexModels,
				mongo.IndexModel{Keys: bson.D{{Key: "timestamp", Value: -1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "source_id", Value: 1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "sink_id", Value: 1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "workflow_id", Value: 1}}},
			)
		case "workflows":
			indexModels = append(indexModels,
				mongo.IndexModel{Keys: bson.D{{Key: "owner_id", Value: 1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "lease_until", Value: 1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "worker_id", Value: 1}, {Key: "active", Value: 1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "workspace_id", Value: 1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "vhost", Value: 1}}},
			)
		case "workers":
			indexModels = append(indexModels,
				mongo.IndexModel{Keys: bson.D{{Key: "last_seen", Value: -1}}},
			)
		case "audit_logs":
			indexModels = append(indexModels,
				mongo.IndexModel{Keys: bson.D{{Key: "timestamp", Value: -1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "user_id", Value: 1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "entity_type", Value: 1}, {Key: "entity_id", Value: 1}}},
			)
		case "form_submissions":
			// Retention deletes completed submissions oldest first.
			indexModels = append(indexModels,
				mongo.IndexModel{Keys: bson.D{{Key: "status", Value: 1}, {Key: "timestamp", Value: 1}}},
			)
		case "webhook_requests":
			indexModels = append(indexModels,
				mongo.IndexModel{Keys: bson.D{{Key: "timestamp", Value: -1}}},
				mongo.IndexModel{Keys: bson.D{{Key: "path", Value: 1}}},
			)
		case "suspended_messages":
			// The reconciliation loop asks every five seconds for the
			// messages that are due; see the SQL backend's
			// idx_suspended_messages_resume_at.
			indexModels = append(indexModels,
				mongo.IndexModel{Keys: bson.D{{Key: "resume_at", Value: 1}}},
			)
		}

		if len(indexModels) > 0 {
			_, err := coll.Indexes().CreateMany(ctx, indexModels)
			if err != nil {
				return fmt.Errorf("failed to create indexes for %s: %w", collName, err)
			}
		}
	}

	// Workflows saved before nodeclean held copies of their connections,
	// passwords included. Best-effort: reads are cleaned regardless.
	if n, err := s.CleanStoredWorkflows(ctx); err != nil {
		slog.Warn("storage: cleaning saved workflows", "error", err, "rewritten", n)
	} else if n > 0 {
		slog.Info("storage: removed connection copies, captured samples and typed credentials from saved workflows", "documents", n)
	}
	return nil
}

// --- Lease APIs (MongoDB) ---
// Implement atomic lease operations using findOneAndUpdate with conditional filters.
func (s *mongoStorage) AcquireWorkflowLease(ctx context.Context, workflowID, ownerID string, ttlSeconds int) (bool, error) {
	if ttlSeconds <= 0 {
		ttlSeconds = 30
	}
	coll := s.db.Collection("workflows")
	now := time.Now().UTC()
	until := now.Add(time.Duration(ttlSeconds) * time.Second)

	// _id, not "id". CreateWorkflow stores the workflow under _id and
	// GetWorkflow reads it back the same way; these three lease functions
	// filtered on a field no workflow document has, so every one of them
	// matched nothing. Acquire returned (false, nil) -- indistinguishable from
	// "another worker holds it" -- which meant that on MongoDB storage no
	// worker could ever take a lease and therefore no workflow ever started.
	filter := bson.M{
		"_id": workflowID,
		"$or": []bson.M{
			{"owner_id": bson.M{"$exists": false}},
			{"owner_id": nil},
			{"lease_until": bson.M{"$exists": false}},
			{"lease_until": nil},
			{"lease_until": bson.M{"$lt": now}},
			{"owner_id": ownerID},
		},
	}
	update := bson.M{"$set": bson.M{"owner_id": ownerID, "lease_until": until}}
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)

	res := coll.FindOneAndUpdate(ctx, filter, update, opts)
	if errors.Is(res.Err(), mongo.ErrNoDocuments) {
		return false, nil
	}
	if err := res.Err(); err != nil {
		return false, err
	}
	return true, nil
}

func (s *mongoStorage) RenewWorkflowLease(ctx context.Context, workflowID, ownerID string, ttlSeconds int) (bool, error) {
	if ttlSeconds <= 0 {
		ttlSeconds = 30
	}
	coll := s.db.Collection("workflows")
	now := time.Now().UTC()
	until := now.Add(time.Duration(ttlSeconds) * time.Second)

	filter := bson.M{"_id": workflowID, "owner_id": ownerID, "lease_until": bson.M{"$gte": now}}
	update := bson.M{"$set": bson.M{"lease_until": until}}
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)

	res := coll.FindOneAndUpdate(ctx, filter, update, opts)
	if errors.Is(res.Err(), mongo.ErrNoDocuments) {
		return false, nil
	}
	if err := res.Err(); err != nil {
		return false, err
	}
	return true, nil
}

func (s *mongoStorage) ReleaseWorkflowLease(ctx context.Context, workflowID, ownerID string) error {
	coll := s.db.Collection("workflows")
	filter := bson.M{"_id": workflowID, "owner_id": ownerID}
	update := bson.M{"$unset": bson.M{"owner_id": "", "lease_until": ""}}
	_, err := coll.UpdateOne(ctx, filter, update)
	return err
}

func (s *mongoStorage) ListSources(ctx context.Context, filter storage.CommonFilter) ([]storage.Source, int, error) {
	coll := s.db.Collection("sources")
	query := bson.M{}

	if filter.Search != "" {
		query["$or"] = searchAcross(filter.Search, storage.ConnectorSearchFields...)
	}

	if filter.VHost != "" {
		query["vhost"] = filter.VHost
	}

	total, err := coll.CountDocuments(ctx, query)
	if err != nil {
		return nil, 0, err
	}

	// Newest first, with _id to break ties, because Skip/Limit below slices
	// whatever order this produces. Matches the SQL backend.
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: -1}})
	if filter.Limit > 0 {
		opts.SetLimit(int64(filter.Limit))
		if filter.Page > 0 {
			opts.SetSkip(int64((filter.Page - 1) * filter.Limit))
		}
	}

	cursor, err := coll.Find(ctx, query, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cursor.Close(ctx)

	sources := []storage.Source{}
	for cursor.Next(ctx) {
		var src struct {
			storage.Source `bson:",inline"`
			ID             string `bson:"_id"`
		}
		if err := cursor.Decode(&src); err != nil {
			return nil, 0, err
		}
		src.Source.ID = src.ID
		src.Config = configsecrets.Decrypt(src.Config)
		sources = append(sources, src.Source)
	}

	return sources, int(total), nil
}

func (s *mongoStorage) CreateSource(ctx context.Context, src storage.Source) error {
	if src.ID == "" {
		src.ID = uuid.New().String()
	}
	src.Config = configsecrets.Encrypt(src.Config)
	// The list sorts on this, so every row needs one; a caller that supplies one
	// — a backup being restored — keeps it. Matches the SQL backend.
	if src.CreatedAt.IsZero() {
		src.CreatedAt = time.Now()
	}

	coll := s.db.Collection("sources")
	_, err := coll.InsertOne(ctx, bson.M{
		"_id":        src.ID,
		"created_at": src.CreatedAt,
		"name":       src.Name,
		"type":       src.Type,
		"vhost":      src.VHost,
		"active":     src.Active,
		"status":     src.Status,
		"worker_id":  src.WorkerID,
		"config":     src.Config,
		"sample":     src.Sample,
		"state":      src.State,
	})
	return err
}

func (s *mongoStorage) UpdateSource(ctx context.Context, src storage.Source) error {
	src.Config = configsecrets.Encrypt(src.Config)
	coll := s.db.Collection("sources")
	_, err := coll.UpdateOne(ctx, bson.M{"_id": src.ID}, bson.M{"$set": bson.M{
		"name":      src.Name,
		"type":      src.Type,
		"vhost":     src.VHost,
		"active":    src.Active,
		"status":    src.Status,
		"worker_id": src.WorkerID,
		"config":    src.Config,
		"sample":    src.Sample,
		"state":     src.State,
	}})
	return err
}

func (s *mongoStorage) UpdateSourceState(ctx context.Context, id string, state map[string]string) error {
	coll := s.db.Collection("sources")
	_, err := coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{"state": state}})
	return err
}

func (s *mongoStorage) UpdateSourceSample(ctx context.Context, id string, sample string) error {
	coll := s.db.Collection("sources")
	_, err := coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{"sample": sample}})
	return err
}

func (s *mongoStorage) UpdateSourceStatus(ctx context.Context, id string, status string) error {
	coll := s.db.Collection("sources")
	_, err := coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{"status": status}})
	return err
}

func (s *mongoStorage) DeleteSource(ctx context.Context, id string) error {
	coll := s.db.Collection("sources")
	_, err := coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}

func (s *mongoStorage) GetSource(ctx context.Context, id string) (storage.Source, error) {
	coll := s.db.Collection("sources")
	var src struct {
		storage.Source `bson:",inline"`
		ID             string `bson:"_id"`
	}
	err := coll.FindOne(ctx, bson.M{"_id": id}).Decode(&src)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return storage.Source{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.Source{}, err
	}
	src.Source.ID = src.ID
	src.Config = configsecrets.Decrypt(src.Config)
	return src.Source, nil
}

func (s *mongoStorage) ListSinks(ctx context.Context, filter storage.CommonFilter) ([]storage.Sink, int, error) {
	coll := s.db.Collection("sinks")
	query := bson.M{}

	if filter.Search != "" {
		query["$or"] = searchAcross(filter.Search, storage.ConnectorSearchFields...)
	}

	if filter.VHost != "" {
		query["vhost"] = filter.VHost
	}

	total, err := coll.CountDocuments(ctx, query)
	if err != nil {
		return nil, 0, err
	}

	// Newest first, with _id to break ties, because Skip/Limit below slices
	// whatever order this produces. Matches the SQL backend.
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: -1}})
	if filter.Limit > 0 {
		opts.SetLimit(int64(filter.Limit))
		if filter.Page > 0 {
			opts.SetSkip(int64((filter.Page - 1) * filter.Limit))
		}
	}

	cursor, err := coll.Find(ctx, query, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cursor.Close(ctx)

	sinks := []storage.Sink{}
	for cursor.Next(ctx) {
		var snk struct {
			storage.Sink `bson:",inline"`
			ID           string `bson:"_id"`
		}
		if err := cursor.Decode(&snk); err != nil {
			return nil, 0, err
		}
		snk.Sink.ID = snk.ID
		snk.Config = configsecrets.Decrypt(snk.Config)
		sinks = append(sinks, snk.Sink)
	}

	return sinks, int(total), nil
}

func (s *mongoStorage) CreateSink(ctx context.Context, snk storage.Sink) error {
	if snk.ID == "" {
		snk.ID = uuid.New().String()
	}
	snk.Config = configsecrets.Encrypt(snk.Config)
	// The list sorts on this, so every row needs one; a caller that supplies one
	// — a backup being restored — keeps it. Matches the SQL backend.
	if snk.CreatedAt.IsZero() {
		snk.CreatedAt = time.Now()
	}

	coll := s.db.Collection("sinks")
	_, err := coll.InsertOne(ctx, bson.M{
		"_id":        snk.ID,
		"created_at": snk.CreatedAt,
		"name":       snk.Name,
		"type":       snk.Type,
		"vhost":      snk.VHost,
		"active":     snk.Active,
		"status":     snk.Status,
		"worker_id":  snk.WorkerID,
		"config":     snk.Config,
	})
	return err
}

func (s *mongoStorage) UpdateSink(ctx context.Context, snk storage.Sink) error {
	snk.Config = configsecrets.Encrypt(snk.Config)
	coll := s.db.Collection("sinks")
	_, err := coll.UpdateOne(ctx, bson.M{"_id": snk.ID}, bson.M{"$set": bson.M{
		"name":      snk.Name,
		"type":      snk.Type,
		"vhost":     snk.VHost,
		"active":    snk.Active,
		"status":    snk.Status,
		"worker_id": snk.WorkerID,
		"config":    snk.Config,
	}})
	return err
}

func (s *mongoStorage) UpdateSinkStatus(ctx context.Context, id string, status string) error {
	coll := s.db.Collection("sinks")
	_, err := coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{"status": status}})
	return err
}

func (s *mongoStorage) DeleteSink(ctx context.Context, id string) error {
	coll := s.db.Collection("sinks")
	_, err := coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}

func (s *mongoStorage) GetSink(ctx context.Context, id string) (storage.Sink, error) {
	coll := s.db.Collection("sinks")
	var snk struct {
		storage.Sink `bson:",inline"`
		ID           string `bson:"_id"`
	}
	err := coll.FindOne(ctx, bson.M{"_id": id}).Decode(&snk)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return storage.Sink{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.Sink{}, err
	}
	snk.Sink.ID = snk.ID
	snk.Config = configsecrets.Decrypt(snk.Config)
	return snk.Sink, nil
}

func (s *mongoStorage) ListUsers(ctx context.Context, filter storage.CommonFilter) ([]storage.User, int, error) {
	coll := s.db.Collection("users")
	query := bson.M{}

	if filter.Search != "" {
		query["$or"] = searchAcross(filter.Search, storage.UserSearchFields...)
	}

	total, err := coll.CountDocuments(ctx, query)
	if err != nil {
		return nil, 0, err
	}

	// Newest first, with _id to break ties, because Skip/Limit below slices
	// whatever order this produces. Matches the SQL backend.
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: -1}})
	if filter.Limit > 0 {
		opts.SetLimit(int64(filter.Limit))
		if filter.Page > 0 {
			opts.SetSkip(int64((filter.Page - 1) * filter.Limit))
		}
	}

	cursor, err := coll.Find(ctx, query, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cursor.Close(ctx)

	users := []storage.User{}
	for cursor.Next(ctx) {
		var u struct {
			storage.User `bson:",inline"`
			ID           string `bson:"_id"`
		}
		if err := cursor.Decode(&u); err != nil {
			return nil, 0, err
		}
		u.User.ID = u.ID
		u.Password = "" // Don't return password
		users = append(users, u.User)
	}

	return users, int(total), nil
}

func (s *mongoStorage) CreateUser(ctx context.Context, user storage.User) error {
	if user.ID == "" {
		user.ID = uuid.New().String()
	}
	// The list sorts on this, so every row needs one; a caller that supplies one
	// — a backup being restored — keeps it. Matches the SQL backend.
	if user.CreatedAt.IsZero() {
		user.CreatedAt = time.Now()
	}
	coll := s.db.Collection("users")
	_, err := coll.InsertOne(ctx, bson.M{
		"_id":                user.ID,
		"created_at":         user.CreatedAt,
		"username":           user.Username,
		"password":           user.Password,
		"full_name":          user.FullName,
		"email":              user.Email,
		"role":               user.Role,
		"vhosts":             user.VHosts,
		"two_factor_enabled": user.TwoFactorEnabled,
		"two_factor_secret":  user.TwoFactorSecret,
	})
	return err
}

func (s *mongoStorage) UpdateUser(ctx context.Context, user storage.User) error {
	coll := s.db.Collection("users")
	update := bson.M{
		"username":           user.Username,
		"full_name":          user.FullName,
		"email":              user.Email,
		"role":               user.Role,
		"vhosts":             user.VHosts,
		"two_factor_enabled": user.TwoFactorEnabled,
		"two_factor_secret":  user.TwoFactorSecret,
	}
	if user.Password != "" {
		update["password"] = user.Password
	}
	_, err := coll.UpdateOne(ctx, bson.M{"_id": user.ID}, bson.M{"$set": update})
	return err
}

func (s *mongoStorage) DeleteUser(ctx context.Context, id string) error {
	coll := s.db.Collection("users")
	_, err := coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}

func (s *mongoStorage) GetUser(ctx context.Context, id string) (storage.User, error) {
	coll := s.db.Collection("users")
	var u struct {
		storage.User `bson:",inline"`
		ID           string `bson:"_id"`
	}
	err := coll.FindOne(ctx, bson.M{"_id": id}).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return storage.User{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.User{}, err
	}
	u.User.ID = u.ID
	return u.User, nil
}

func (s *mongoStorage) GetUserByUsername(ctx context.Context, username string) (storage.User, error) {
	coll := s.db.Collection("users")
	var u struct {
		storage.User `bson:",inline"`
		ID           string `bson:"_id"`
	}
	err := coll.FindOne(ctx, bson.M{"username": username}).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return storage.User{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.User{}, err
	}
	u.User.ID = u.ID
	return u.User, nil
}

func (s *mongoStorage) GetUserByEmail(ctx context.Context, email string) (storage.User, error) {
	coll := s.db.Collection("users")
	var u struct {
		storage.User `bson:",inline"`
		ID           string `bson:"_id"`
	}
	err := coll.FindOne(ctx, bson.M{"email": email}).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return storage.User{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.User{}, err
	}
	u.User.ID = u.ID
	return u.User, nil
}

func (s *mongoStorage) ListVHosts(ctx context.Context, filter storage.CommonFilter) ([]storage.VHost, int, error) {
	coll := s.db.Collection("vhosts")
	query := bson.M{}

	if filter.Search != "" {
		query["$or"] = searchAcross(filter.Search, storage.VHostSearchFields...)
	}

	total, err := coll.CountDocuments(ctx, query)
	if err != nil {
		return nil, 0, err
	}

	// Newest first, with _id to break ties, because Skip/Limit below slices
	// whatever order this produces. Matches the SQL backend.
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: -1}})
	if filter.Limit > 0 {
		opts.SetLimit(int64(filter.Limit))
		if filter.Page > 0 {
			opts.SetSkip(int64((filter.Page - 1) * filter.Limit))
		}
	}

	cursor, err := coll.Find(ctx, query, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cursor.Close(ctx)

	vhosts := []storage.VHost{}
	for cursor.Next(ctx) {
		var v struct {
			storage.VHost `bson:",inline"`
			ID            string `bson:"_id"`
		}
		if err := cursor.Decode(&v); err != nil {
			return nil, 0, err
		}
		v.VHost.ID = v.ID
		vhosts = append(vhosts, v.VHost)
	}

	return vhosts, int(total), nil
}

func (s *mongoStorage) CreateVHost(ctx context.Context, vhost storage.VHost) error {
	if vhost.ID == "" {
		vhost.ID = uuid.New().String()
	}
	// The list sorts on this, so every row needs one; a caller that supplies one
	// — a backup being restored — keeps it. Matches the SQL backend.
	if vhost.CreatedAt.IsZero() {
		vhost.CreatedAt = time.Now()
	}
	coll := s.db.Collection("vhosts")
	_, err := coll.InsertOne(ctx, bson.M{
		"_id":         vhost.ID,
		"created_at":  vhost.CreatedAt,
		"name":        vhost.Name,
		"description": vhost.Description,
	})
	return err
}

// DeleteVHost removes the vhost and the secrets, models, prediction logs,
// training scripts, ML jobs, ML quotas and AI budget it holds. All are keyed
// by the vhost's name, so one left behind would be inherited by the next vhost
// created under that name.
func (s *mongoStorage) DeleteVHost(ctx context.Context, id string) error {
	vhost, err := s.GetVHost(ctx, id)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return err
	}
	if err == nil && vhost.Name != "" {
		if err := s.DeleteVHostSecrets(ctx, vhost.Name); err != nil {
			return err
		}
		if err := s.DeleteMLModels(ctx, vhost.Name); err != nil {
			return err
		}
		if err := s.DeleteMLPredictionLogs(ctx, vhost.Name, ""); err != nil {
			return err
		}
		if err := s.DeleteMLScripts(ctx, vhost.Name); err != nil {
			return err
		}
		if _, err := s.DeleteMLBlobs(ctx, vhost.Name, ""); err != nil {
			return err
		}
		if err := s.DeleteMLJobs(ctx, vhost.Name); err != nil {
			return err
		}
		if err := s.DeleteMLQuotas(ctx, vhost.Name); err != nil {
			return err
		}
		if err := s.DeleteMLSchedules(ctx, vhost.Name); err != nil {
			return err
		}
		if err := s.DeleteMLFeedback(ctx, vhost.Name, ""); err != nil {
			return err
		}
		if err := s.DeleteAIBudgets(ctx, vhost.Name); err != nil {
			return err
		}
		if err := s.DeleteAISettings(ctx, vhost.Name); err != nil {
			return err
		}
		if err := s.DeleteAgents(ctx, vhost.Name); err != nil {
			return err
		}
	}
	coll := s.db.Collection("vhosts")
	_, err = coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}

func (s *mongoStorage) GetVHost(ctx context.Context, id string) (storage.VHost, error) {
	coll := s.db.Collection("vhosts")
	var v struct {
		storage.VHost `bson:",inline"`
		ID            string `bson:"_id"`
	}
	err := coll.FindOne(ctx, bson.M{"_id": id}).Decode(&v)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return storage.VHost{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.VHost{}, err
	}
	v.VHost.ID = v.ID
	return v.VHost, nil
}

func (s *mongoStorage) ListWorkflows(ctx context.Context, filter storage.CommonFilter) ([]storage.Workflow, int, error) {
	coll := s.db.Collection("workflows")
	query := bson.M{}

	if filter.Search != "" {
		query["$or"] = searchAcross(filter.Search, storage.WorkflowSearchFields...)
	}

	if filter.VHost != "" {
		query["vhost"] = filter.VHost
	}

	if filter.WorkspaceID != "" {
		query["workspace_id"] = filter.WorkspaceID
	}
	// Un-assignment is written as "", but documents predating the field have
	// no key at all.
	if filter.WithoutWorkspace {
		query["$or"] = []bson.M{
			{"workspace_id": ""},
			{"workspace_id": bson.M{"$exists": false}},
		}
	}

	total, err := coll.CountDocuments(ctx, query)
	if err != nil {
		return nil, 0, err
	}

	// Newest first, with _id to break ties, because Skip/Limit below slices
	// whatever order this produces — an unordered one can put the same workflow
	// on two pages and leave another off both. Matches the SQL backend.
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: -1}})
	if filter.Limit > 0 {
		opts.SetLimit(int64(filter.Limit))
		if filter.Page > 0 {
			opts.SetSkip(int64((filter.Page - 1) * filter.Limit))
		}
	}

	cursor, err := coll.Find(ctx, query, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cursor.Close(ctx)

	wfs := []storage.Workflow{}
	for cursor.Next(ctx) {
		var wf struct {
			storage.Workflow `bson:",inline"`
			ID               string `bson:"_id"`
			// LegacyDeadLetterSinkID is the dead-letter sink an earlier release
			// named; a workflow that had one keeps its dead letters.
			LegacyDeadLetterSinkID string `bson:"dead_letter_sink_id"`
		}
		if err := cursor.Decode(&wf); err != nil {
			return nil, 0, err
		}
		wf.Workflow.ID = wf.ID
		wf.DeadLetters = wf.DeadLetters || wf.LegacyDeadLetterSinkID != ""
		wf.Nodes, _ = nodeclean.Nodes(wf.Nodes)
		wfs = append(wfs, wf.Workflow)
	}

	return wfs, int(total), nil
}

func (s *mongoStorage) ListWorkspaces(ctx context.Context) ([]storage.Workspace, error) {
	cursor, err := s.db.Collection("workspaces").Find(ctx, bson.M{}, options.Find().SetSort(bson.M{"name": 1}))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	wss := []storage.Workspace{}
	if err := cursor.All(ctx, &wss); err != nil {
		return nil, err
	}
	return wss, nil
}

func (s *mongoStorage) CreateWorkspace(ctx context.Context, ws storage.Workspace) error {
	if ws.ID == "" {
		ws.ID = bson.NewObjectID().Hex()
	}
	if ws.CreatedAt.IsZero() {
		ws.CreatedAt = time.Now()
	}
	_, err := s.db.Collection("workspaces").InsertOne(ctx, ws)
	return err
}

// UpdateWorkspace rewrites the mutable fields. id and created_at are left
// alone: a rename must not orphan the members keyed on the id.
func (s *mongoStorage) UpdateWorkspace(ctx context.Context, ws storage.Workspace) error {
	res, err := s.db.Collection("workspaces").UpdateOne(ctx,
		bson.M{"id": ws.ID},
		bson.M{"$set": bson.M{
			"name":           ws.Name,
			"description":    ws.Description,
			"max_workflows":  ws.MaxWorkflows,
			"max_cpu":        ws.MaxCPU,
			"max_memory":     ws.MaxMemory,
			"max_throughput": ws.MaxThroughput,
		}},
	)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return storage.ErrNotFound
	}
	return nil
}

func (s *mongoStorage) DeleteWorkspace(ctx context.Context, id string) error {
	_, err := s.db.Collection("workspaces").DeleteOne(ctx, bson.M{"id": id})
	return err
}

// ClearWorkspaceAssignments un-assigns the workspace's members across the three
// collections that carry workspace_id. See the interface comment for why a
// delete without this leaves unreachable references behind.
func (s *mongoStorage) ClearWorkspaceAssignments(ctx context.Context, workspaceID string) (int, error) {
	if workspaceID == "" {
		return 0, nil
	}
	total := 0
	for _, coll := range []string{"workflows", "sources", "sinks"} {
		res, err := s.db.Collection(coll).UpdateMany(ctx,
			bson.M{"workspace_id": workspaceID},
			bson.M{"$set": bson.M{"workspace_id": ""}},
		)
		if err != nil {
			return total, err
		}
		total += int(res.ModifiedCount)
	}
	return total, nil
}

func (s *mongoStorage) GetWorkspace(ctx context.Context, id string) (storage.Workspace, error) {
	var ws storage.Workspace
	err := s.db.Collection("workspaces").FindOne(ctx, bson.M{"id": id}).Decode(&ws)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return storage.Workspace{}, storage.ErrNotFound
		}
		return storage.Workspace{}, err
	}
	return ws, nil
}

func (s *mongoStorage) CreateWorkflow(ctx context.Context, wf storage.Workflow) error {
	wf.Name = strings.TrimSpace(wf.Name)
	if wf.ID == "" {
		wf.ID = uuid.New().String()
	}
	// The list sorts on this, so every row needs one; a caller that supplies one
	// — a backup being restored — keeps it. Matches the SQL backend.
	if wf.CreatedAt.IsZero() {
		wf.CreatedAt = time.Now()
	}
	nodes, err := nodeclean.ForWrite(ctx, s, wf.VHost, wf.ID, wf.Nodes)
	if err != nil {
		return err
	}
	wf.Nodes = nodes
	coll := s.db.Collection("workflows")
	_, err = coll.InsertOne(ctx, bson.M{
		"_id":                    wf.ID,
		"created_at":             wf.CreatedAt,
		"name":                   wf.Name,
		"vhost":                  wf.VHost,
		"active":                 wf.Active,
		"status":                 wf.Status,
		"worker_id":              wf.WorkerID,
		"nodes":                  wf.Nodes,
		"edges":                  wf.Edges,
		"dead_letter_sink_id":    "",
		"dead_letters":           wf.DeadLetters,
		"dead_letter_key_fields": wf.DeadLetterKeyFields,
		"prioritize_dlq":         wf.PrioritizeDLQ,
		"max_retries":            wf.MaxRetries,
		"retry_interval":         wf.RetryInterval,
		"reconnect_interval":     wf.ReconnectInterval,
		"dry_run":                wf.DryRun,
		"schema_type":            wf.SchemaType,
		"schema":                 wf.Schema,
		"cron":                   wf.Cron,
		"idle_timeout":           wf.IdleTimeout,
		"tier":                   wf.Tier,
		"retention_days":         wf.RetentionDays,
		"dlq_threshold":          wf.DLQThreshold,
		"trace_sample_rate":      wf.TraceSampleRate,
		"tags":                   wf.Tags,
		"workspace_id":           wf.WorkspaceID,
		"trace_retention":        wf.TraceRetention,
		"audit_retention":        wf.AuditRetention,
		"cpu_request":            wf.CPURequest,
		"memory_request":         wf.MemoryRequest,
		"throughput_request":     wf.ThroughputRequest,
		"on_failure":             wf.OnFailure,
	})
	return err
}

func (s *mongoStorage) UpdateWorkflow(ctx context.Context, wf storage.Workflow) error {
	wf.Name = strings.TrimSpace(wf.Name)
	nodes, err := nodeclean.ForWrite(ctx, s, wf.VHost, wf.ID, wf.Nodes)
	if err != nil {
		return err
	}
	wf.Nodes = nodes
	coll := s.db.Collection("workflows")
	_, err = coll.UpdateOne(ctx, bson.M{"_id": wf.ID}, bson.M{"$set": bson.M{
		"name":                   wf.Name,
		"vhost":                  wf.VHost,
		"active":                 wf.Active,
		"status":                 wf.Status,
		"worker_id":              wf.WorkerID,
		"nodes":                  wf.Nodes,
		"edges":                  wf.Edges,
		"dead_letter_sink_id":    "",
		"dead_letters":           wf.DeadLetters,
		"dead_letter_key_fields": wf.DeadLetterKeyFields,
		"prioritize_dlq":         wf.PrioritizeDLQ,
		"max_retries":            wf.MaxRetries,
		"retry_interval":         wf.RetryInterval,
		"reconnect_interval":     wf.ReconnectInterval,
		"dry_run":                wf.DryRun,
		"schema_type":            wf.SchemaType,
		"schema":                 wf.Schema,
		"cron":                   wf.Cron,
		"idle_timeout":           wf.IdleTimeout,
		"tier":                   wf.Tier,
		"retention_days":         wf.RetentionDays,
		"dlq_threshold":          wf.DLQThreshold,
		"trace_sample_rate":      wf.TraceSampleRate,
		"tags":                   wf.Tags,
		"workspace_id":           wf.WorkspaceID,
		"trace_retention":        wf.TraceRetention,
		"audit_retention":        wf.AuditRetention,
		"cpu_request":            wf.CPURequest,
		"memory_request":         wf.MemoryRequest,
		"throughput_request":     wf.ThroughputRequest,
		"on_failure":             wf.OnFailure,
	}})
	return err
}

// SetWorkflowHalt records the pause the workflow is in; nil clears it. It is
// the only write of the field: UpdateWorkflow leaves it alone.
func (s *mongoStorage) SetWorkflowHalt(ctx context.Context, id string, h *storage.WorkflowHalt) error {
	coll := s.db.Collection("workflows")
	update := bson.M{"$unset": bson.M{"halt": ""}}
	if h != nil {
		update = bson.M{"$set": bson.M{"halt": h}}
	}
	_, err := coll.UpdateOne(ctx, bson.M{"_id": id}, update)
	return err
}

func (s *mongoStorage) UpdateWorkflowStatus(ctx context.Context, id string, status string) error {
	coll := s.db.Collection("workflows")
	_, err := coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{"status": status}})
	return err
}

func (s *mongoStorage) UpdateWorkflowStats(ctx context.Context, id string, processed, errors, lag uint64) error {
	coll := s.db.Collection("workflows")
	_, err := coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{
		"total_processed": processed,
		"total_errors":    errors,
		"total_lag":       lag,
	}})
	return err
}

func (s *mongoStorage) DeleteWorkflow(ctx context.Context, id string) error {
	coll := s.db.Collection("workflows")
	_, err := coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}

func (s *mongoStorage) GetWorkflow(ctx context.Context, id string) (storage.Workflow, error) {
	coll := s.db.Collection("workflows")
	var wf struct {
		storage.Workflow `bson:",inline"`
		ID               string `bson:"_id"`
		// LegacyDeadLetterSinkID is the dead-letter sink an earlier release
		// named; a workflow that had one keeps its dead letters.
		LegacyDeadLetterSinkID string `bson:"dead_letter_sink_id"`
	}
	err := coll.FindOne(ctx, bson.M{"_id": id}).Decode(&wf)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return storage.Workflow{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.Workflow{}, err
	}
	wf.Workflow.ID = wf.ID
	wf.DeadLetters = wf.DeadLetters || wf.LegacyDeadLetterSinkID != ""
	wf.Nodes, _ = nodeclean.Nodes(wf.Nodes)
	return wf.Workflow, nil
}

func (s *mongoStorage) ListWorkers(ctx context.Context, filter storage.CommonFilter) ([]storage.Worker, int, error) {
	coll := s.db.Collection("workers")
	query := bson.M{}

	if filter.Search != "" {
		query["$or"] = searchAcross(filter.Search, storage.WorkerSearchFields...)
	}

	total, err := coll.CountDocuments(ctx, query)
	if err != nil {
		return nil, 0, err
	}

	// Newest first, with _id to break ties, because Skip/Limit below slices
	// whatever order this produces. Matches the SQL backend.
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: -1}})
	if filter.Limit > 0 {
		opts.SetLimit(int64(filter.Limit))
		if filter.Page > 0 {
			opts.SetSkip(int64((filter.Page - 1) * filter.Limit))
		}
	}

	cursor, err := coll.Find(ctx, query, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cursor.Close(ctx)

	workers := []storage.Worker{}
	for cursor.Next(ctx) {
		var w struct {
			storage.Worker `bson:",inline"`
			ID             string `bson:"_id"`
		}
		if err := cursor.Decode(&w); err != nil {
			return nil, 0, err
		}
		w.Worker.ID = w.ID
		workers = append(workers, w.Worker)
	}

	return workers, int(total), nil
}

func (s *mongoStorage) CreateWorker(ctx context.Context, worker storage.Worker) error {
	if worker.ID == "" {
		worker.ID = uuid.New().String()
	}
	if worker.Token == "" {
		worker.Token = uuid.New().String()
	}
	// The list sorts on this, so every row needs one; a caller that supplies one
	// — a backup being restored — keeps it. Matches the SQL backend.
	if worker.CreatedAt.IsZero() {
		worker.CreatedAt = time.Now()
	}
	coll := s.db.Collection("workers")
	_, err := coll.InsertOne(ctx, bson.M{
		"_id":          worker.ID,
		"created_at":   worker.CreatedAt,
		"name":         worker.Name,
		"host":         worker.Host,
		"port":         worker.Port,
		"description":  worker.Description,
		"token":        worker.Token,
		"last_seen":    worker.LastSeen,
		"cpu_usage":    worker.CPUUsage,
		"memory_usage": worker.MemoryUsage,

		"cpu_cores":           worker.CPUCores,
		"memory_total_bytes":  worker.MemoryTotalBytes,
		"memory_used_bytes":   worker.MemoryUsedBytes,
		"storage_total_bytes": worker.StorageTotalBytes,
		"storage_used_bytes":  worker.StorageUsedBytes,
	})
	return err
}

func (s *mongoStorage) UpdateWorker(ctx context.Context, worker storage.Worker) error {
	coll := s.db.Collection("workers")
	_, err := coll.UpdateOne(ctx, bson.M{"_id": worker.ID}, bson.M{"$set": bson.M{
		"name":         worker.Name,
		"host":         worker.Host,
		"port":         worker.Port,
		"description":  worker.Description,
		"token":        worker.Token,
		"last_seen":    worker.LastSeen,
		"cpu_usage":    worker.CPUUsage,
		"memory_usage": worker.MemoryUsage,

		"cpu_cores":           worker.CPUCores,
		"memory_total_bytes":  worker.MemoryTotalBytes,
		"memory_used_bytes":   worker.MemoryUsedBytes,
		"storage_total_bytes": worker.StorageTotalBytes,
		"storage_used_bytes":  worker.StorageUsedBytes,
	}})
	return err
}

func (s *mongoStorage) UpdateWorkerHeartbeat(ctx context.Context, id string, res storage.WorkerResources) error {
	coll := s.db.Collection("workers")
	_, err := coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{
		"last_seen":    time.Now(),
		"cpu_usage":    res.CPUUsage,
		"memory_usage": res.MemoryUsage,

		"cpu_cores":           res.CPUCores,
		"memory_total_bytes":  res.MemoryTotalBytes,
		"memory_used_bytes":   res.MemoryUsedBytes,
		"storage_total_bytes": res.StorageTotalBytes,
		"storage_used_bytes":  res.StorageUsedBytes,
	}})
	return err
}

func (s *mongoStorage) DeleteWorker(ctx context.Context, id string) error {
	coll := s.db.Collection("workers")
	_, err := coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}

func (s *mongoStorage) GetWorker(ctx context.Context, id string) (storage.Worker, error) {
	coll := s.db.Collection("workers")
	var w struct {
		storage.Worker `bson:",inline"`
		ID             string `bson:"_id"`
	}
	err := coll.FindOne(ctx, bson.M{"_id": id}).Decode(&w)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return storage.Worker{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.Worker{}, err
	}
	w.Worker.ID = w.ID
	return w.Worker, nil
}

func (s *mongoStorage) ListLogs(ctx context.Context, filter storage.LogFilter) ([]storage.Log, int, error) {
	coll := s.db.Collection("logs")
	query := bson.M{}

	// Time bounds (if provided)
	if !filter.Since.IsZero() || !filter.Until.IsZero() {
		ts := bson.M{}
		if !filter.Since.IsZero() {
			ts["$gte"] = filter.Since
		}
		if !filter.Until.IsZero() {
			ts["$lt"] = filter.Until
		}
		query["timestamp"] = ts
	}

	if filter.SourceID != "" {
		query["source_id"] = filter.SourceID
	}
	if filter.SinkID != "" {
		query["sink_id"] = filter.SinkID
	}
	if filter.WorkflowID != "" {
		query["workflow_id"] = filter.WorkflowID
	}
	if filter.Level != "" {
		query["level"] = filter.Level
	}
	if filter.Action != "" {
		query["action"] = filter.Action
	}
	if filter.Search != "" {
		query["$or"] = searchAcross(filter.Search, storage.LogSearchFields...)
	}

	total, err := coll.CountDocuments(ctx, query)
	if err != nil {
		return nil, 0, err
	}

	opts := options.Find().SetSort(bson.D{{Key: "timestamp", Value: -1}})
	if filter.Limit > 0 {
		opts.SetLimit(int64(filter.Limit))
		if filter.Page > 0 {
			opts.SetSkip(int64((filter.Page - 1) * filter.Limit))
		}
	} else {
		opts.SetLimit(100)
	}

	cursor, err := coll.Find(ctx, query, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cursor.Close(ctx)

	logs := []storage.Log{}
	for cursor.Next(ctx) {
		var l struct {
			storage.Log `bson:",inline"`
			ID          string `bson:"_id"`
		}
		if err := cursor.Decode(&l); err != nil {
			return nil, 0, err
		}
		l.Log.ID = l.ID
		logs = append(logs, l.Log)
	}

	return logs, int(total), nil
}

func (s *mongoStorage) CreateLog(ctx context.Context, l storage.Log) error {
	if l.ID == "" {
		l.ID = uuid.New().String()
	}
	if l.Timestamp.IsZero() {
		l.Timestamp = time.Now()
	}

	coll := s.db.Collection("logs")
	_, err := coll.InsertOne(ctx, bson.M{
		"_id":         l.ID,
		"timestamp":   l.Timestamp,
		"level":       l.Level,
		"message":     l.Message,
		"action":      l.Action,
		"source_id":   l.SourceID,
		"sink_id":     l.SinkID,
		"workflow_id": l.WorkflowID,
		"user_id":     l.UserID,
		"username":    l.Username,
		"data":        l.Data,
	})
	return err
}

func (s *mongoStorage) CreateLogs(ctx context.Context, logs []storage.Log) error {
	if len(logs) == 0 {
		return nil
	}
	var docs []any
	for _, l := range logs {
		if l.ID == "" {
			l.ID = uuid.New().String()
		}
		if l.Timestamp.IsZero() {
			l.Timestamp = time.Now()
		}
		docs = append(docs, bson.M{
			"_id":         l.ID,
			"timestamp":   l.Timestamp,
			"level":       l.Level,
			"message":     l.Message,
			"action":      l.Action,
			"source_id":   l.SourceID,
			"sink_id":     l.SinkID,
			"workflow_id": l.WorkflowID,
			"user_id":     l.UserID,
			"username":    l.Username,
			"data":        l.Data,
		})
	}
	coll := s.db.Collection("logs")
	_, err := coll.InsertMany(ctx, docs)
	return err
}

func (s *mongoStorage) DeleteLogs(ctx context.Context, filter storage.LogFilter) error {
	coll := s.db.Collection("logs")
	query := bson.M{}

	if filter.SourceID != "" {
		query["source_id"] = filter.SourceID
	}
	if filter.SinkID != "" {
		query["sink_id"] = filter.SinkID
	}
	if filter.WorkflowID != "" {
		query["workflow_id"] = filter.WorkflowID
	}
	if filter.Level != "" {
		query["level"] = filter.Level
	}
	if filter.Action != "" {
		query["action"] = filter.Action
	}
	if !filter.Since.IsZero() || !filter.Until.IsZero() {
		ts := bson.M{}
		if !filter.Since.IsZero() {
			ts["$gte"] = filter.Since
		}
		if !filter.Until.IsZero() {
			ts["$lt"] = filter.Until
		}
		query["timestamp"] = ts
	}

	_, err := coll.DeleteMany(ctx, query)
	return err
}

func (s *mongoStorage) PurgeLogs(ctx context.Context, before time.Time) error {
	coll := s.db.Collection("logs")
	_, err := coll.DeleteMany(ctx, bson.M{"timestamp": bson.M{"$lt": before}})
	return err
}

func (s *mongoStorage) GetSetting(ctx context.Context, key string) (string, error) {
	coll := s.db.Collection("settings")
	var res struct {
		Value string `bson:"value"`
	}
	err := coll.FindOne(ctx, bson.M{"_id": key}).Decode(&res)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", nil
	}
	return res.Value, err
}

func (s *mongoStorage) SaveSetting(ctx context.Context, key string, value string) error {
	coll := s.db.Collection("settings")
	opts := options.UpdateOne().SetUpsert(true)
	_, err := coll.UpdateOne(ctx, bson.M{"_id": key}, bson.M{"$set": bson.M{"value": value}}, opts)
	return err
}

func (s *mongoStorage) CreateAuditLog(ctx context.Context, log storage.AuditLog) error {
	if log.ID == "" {
		log.ID = uuid.NewString()
	}
	if log.Timestamp.IsZero() {
		log.Timestamp = time.Now().UTC()
	}
	coll := s.db.Collection("audit_logs")
	_, err := coll.InsertOne(ctx, bson.M{
		"_id":         log.ID,
		"timestamp":   log.Timestamp,
		"user_id":     log.UserID,
		"username":    log.Username,
		"action":      log.Action,
		"entity_type": log.EntityType,
		"entity_id":   log.EntityID,
		"payload":     log.Payload,
		"ip":          log.IP,
		"vhost":       log.VHost,
	})
	return err
}

func (s *mongoStorage) PurgeAuditLogs(ctx context.Context, before time.Time) error {
	coll := s.db.Collection("audit_logs")
	_, err := coll.DeleteMany(ctx, bson.M{"timestamp": bson.M{"$lt": before}})
	return err
}

func (s *mongoStorage) PurgeMessageTraces(ctx context.Context, retention storage.TraceRetention) error {
	coll := s.db.Collection("message_traces")
	// Per workflow, so one workflow's window never decides another's traces.
	for workflowID, cutoff := range retention.Keep {
		if _, err := coll.DeleteMany(ctx, bson.M{
			"workflow_id": workflowID,
			"created_at":  bson.M{"$lt": cutoff},
		}); err != nil {
			return err
		}
	}

	// Traces of workflows that no longer exist, but only when the caller can
	// prove it saw every workflow — see storage.TraceRetention.LiveIsComplete.
	if !retention.LiveIsComplete {
		return nil
	}
	var present []string
	if err := coll.Distinct(ctx, "workflow_id", bson.M{}).Decode(&present); err != nil {
		return err
	}
	gone, ok := retention.Orphans(present)
	if !ok {
		return nil
	}
	for _, workflowID := range gone {
		if err := s.purgeOrphanTraces(ctx, workflowID, retention); err != nil {
			return err
		}
	}
	return nil
}

// purgeOrphanTraces removes a workflow's traces older than the moment the
// sweep read its workflow list, or all of them when that moment is unknown.
func (s *mongoStorage) purgeOrphanTraces(ctx context.Context, workflowID string, retention storage.TraceRetention) error {
	cutoff, bounded := retention.OrphanCutoff()
	if !bounded {
		return s.DeleteWorkflowMessageTraces(ctx, workflowID)
	}
	_, err := s.db.Collection("message_traces").DeleteMany(ctx, bson.M{
		"workflow_id": workflowID,
		"created_at":  bson.M{"$lt": cutoff},
	})
	return err
}

func (s *mongoStorage) DeleteWorkflowMessageTraces(ctx context.Context, workflowID string) error {
	_, err := s.db.Collection("message_traces").DeleteMany(ctx, bson.M{"workflow_id": workflowID})
	return err
}

func (s *mongoStorage) CreateWebhookRequest(ctx context.Context, req storage.WebhookRequest) error {
	if req.ID == "" {
		req.ID = uuid.NewString()
	}
	if req.Timestamp.IsZero() {
		req.Timestamp = time.Now().UTC()
	}
	coll := s.db.Collection("webhook_requests")
	_, err := coll.InsertOne(ctx, bson.M{
		"_id":       req.ID,
		"timestamp": req.Timestamp,
		"path":      req.Path,
		"method":    req.Method,
		"headers":   req.Headers,
		"body":      req.Body,
	})
	if err != nil {
		return err
	}

	// Keep only last 50 requests per path
	opts := options.Find().SetSort(bson.D{{Key: "timestamp", Value: -1}}).SetSkip(50).SetProjection(bson.M{"_id": 1})
	cursor, err := coll.Find(ctx, bson.M{"path": req.Path}, opts)
	if err == nil {
		defer cursor.Close(ctx)
		var toDelete []string
		for cursor.Next(ctx) {
			var d struct {
				ID string `bson:"_id"`
			}
			if err := cursor.Decode(&d); err == nil {
				toDelete = append(toDelete, d.ID)
			}
		}
		if len(toDelete) > 0 {
			_, _ = coll.DeleteMany(ctx, bson.M{"_id": bson.M{"$in": toDelete}})
		}
	}

	return nil
}

func (s *mongoStorage) ListWebhookRequests(ctx context.Context, filter storage.WebhookRequestFilter) ([]storage.WebhookRequest, int, error) {
	coll := s.db.Collection("webhook_requests")
	query := bson.M{}
	if filter.Path != "" {
		query["path"] = filter.Path
	}

	total, err := coll.CountDocuments(ctx, query)
	if err != nil {
		return nil, 0, err
	}

	opts := options.Find().SetSort(bson.D{{Key: "timestamp", Value: -1}})
	if filter.Limit > 0 {
		opts.SetLimit(int64(filter.Limit))
		if filter.Page > 0 {
			opts.SetSkip(int64((filter.Page - 1) * filter.Limit))
		}
	} else {
		opts.SetLimit(100)
	}

	cursor, err := coll.Find(ctx, query, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cursor.Close(ctx)

	requests := []storage.WebhookRequest{}
	for cursor.Next(ctx) {
		var r struct {
			storage.WebhookRequest `bson:",inline"`
			ID                     string `bson:"_id"`
		}
		if err := cursor.Decode(&r); err != nil {
			return nil, 0, err
		}
		r.WebhookRequest.ID = r.ID
		requests = append(requests, r.WebhookRequest)
	}
	return requests, int(total), nil
}

func (s *mongoStorage) GetWebhookRequest(ctx context.Context, id string) (storage.WebhookRequest, error) {
	coll := s.db.Collection("webhook_requests")
	var r struct {
		storage.WebhookRequest `bson:",inline"`
		ID                     string `bson:"_id"`
	}
	err := coll.FindOne(ctx, bson.M{"_id": id}).Decode(&r)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return storage.WebhookRequest{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.WebhookRequest{}, err
	}
	r.WebhookRequest.ID = r.ID
	return r.WebhookRequest, nil
}

func (s *mongoStorage) DeleteWebhookRequests(ctx context.Context, filter storage.WebhookRequestFilter) error {
	coll := s.db.Collection("webhook_requests")
	query := bson.M{}
	if filter.Path != "" {
		query["path"] = filter.Path
	}
	_, err := coll.DeleteMany(ctx, query)
	return err
}

func (s *mongoStorage) CreateFormSubmission(ctx context.Context, sub storage.FormSubmission) error {
	coll := s.db.Collection("form_submissions")
	_, err := coll.InsertOne(ctx, sub)
	return err
}

func (s *mongoStorage) ListFormSubmissions(ctx context.Context, filter storage.FormSubmissionFilter) ([]storage.FormSubmission, int, error) {
	coll := s.db.Collection("form_submissions")
	query := bson.M{}
	if filter.Path != "" {
		query["path"] = filter.Path
	}
	if filter.Status != "" {
		query["status"] = filter.Status
	}

	opts := options.Find().SetSort(bson.D{{Key: "timestamp", Value: 1}})
	if filter.Limit > 0 {
		opts.SetLimit(int64(filter.Limit))
		opts.SetSkip(int64((filter.Page - 1) * filter.Limit))
	}

	total, err := coll.CountDocuments(ctx, query)
	if err != nil {
		return nil, 0, err
	}

	cursor, err := coll.Find(ctx, query, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cursor.Close(ctx)

	var submissions []storage.FormSubmission
	if err := cursor.All(ctx, &submissions); err != nil {
		return nil, 0, err
	}
	return submissions, int(total), nil
}

func (s *mongoStorage) GetFormSubmission(ctx context.Context, id string) (storage.FormSubmission, error) {
	coll := s.db.Collection("form_submissions")
	var sub storage.FormSubmission
	err := coll.FindOne(ctx, bson.M{"id": id}).Decode(&sub)
	return sub, err
}

func (s *mongoStorage) UpdateFormSubmissionStatus(ctx context.Context, id string, status string) error {
	coll := s.db.Collection("form_submissions")
	_, err := coll.UpdateOne(ctx, bson.M{"id": id}, bson.M{"$set": bson.M{"status": status}})
	return err
}

func (s *mongoStorage) DeleteFormSubmissions(ctx context.Context, filter storage.FormSubmissionFilter) error {
	coll := s.db.Collection("form_submissions")
	query := bson.M{}
	if filter.Path != "" {
		query["path"] = filter.Path
	}
	if filter.Status != "" {
		query["status"] = filter.Status
	}
	_, err := coll.DeleteMany(ctx, query)
	return err
}

func (s *mongoStorage) ListAuditLogs(ctx context.Context, filter storage.AuditFilter) ([]storage.AuditLog, int, error) {
	coll := s.db.Collection("audit_logs")
	query := bson.M{}

	if filter.Search != "" {
		query["$or"] = searchAcross(filter.Search, storage.AuditLogSearchFields...)
	}
	if filter.VHost != "" {
		query["vhost"] = filter.VHost
	}
	if filter.UserID != "" {
		query["user_id"] = filter.UserID
	}
	if filter.EntityType != "" {
		query["entity_type"] = filter.EntityType
	}
	if filter.EntityID != "" {
		query["entity_id"] = filter.EntityID
	}
	if filter.Action != "" {
		query["action"] = filter.Action
	}
	if filter.From != nil || filter.To != nil {
		tsQuery := bson.M{}
		if filter.From != nil {
			tsQuery["$gte"] = *filter.From
		}
		if filter.To != nil {
			tsQuery["$lte"] = *filter.To
		}
		query["timestamp"] = tsQuery
	}

	total, err := coll.CountDocuments(ctx, query)
	if err != nil {
		return nil, 0, err
	}

	opts := options.Find().SetSort(bson.D{{Key: "timestamp", Value: -1}})
	if filter.Limit > 0 {
		opts.SetLimit(int64(filter.Limit))
		if filter.Page > 0 {
			opts.SetSkip(int64((filter.Page - 1) * filter.Limit))
		}
	}

	cursor, err := coll.Find(ctx, query, opts)
	if err != nil {
		return nil, 0, err
	}
	defer cursor.Close(ctx)

	logs := []storage.AuditLog{}
	for cursor.Next(ctx) {
		var l struct {
			storage.AuditLog `bson:",inline"`
			ID               string `bson:"_id"`
		}
		if err := cursor.Decode(&l); err != nil {
			return nil, 0, err
		}
		l.AuditLog.ID = l.ID
		logs = append(logs, l.AuditLog)
	}

	return logs, int(total), nil
}

func (s *mongoStorage) UpdateNodeState(ctx context.Context, workflowID, nodeID string, state any) error {
	coll := s.db.Collection("node_states")
	opts := options.UpdateOne().SetUpsert(true)
	_, err := coll.UpdateOne(ctx, bson.M{"workflow_id": workflowID, "node_id": nodeID}, bson.M{"$set": bson.M{"state": state, "updated_at": time.Now()}}, opts)
	return err
}

func (s *mongoStorage) GetNodeStates(ctx context.Context, workflowID string) (map[string]any, error) {
	coll := s.db.Collection("node_states")
	cursor, err := coll.Find(ctx, bson.M{"workflow_id": workflowID})
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	states := make(map[string]any)
	for cursor.Next(ctx) {
		var res struct {
			NodeID string `bson:"node_id"`
			State  any    `bson:"state"`
		}
		if err := cursor.Decode(&res); err != nil {
			return nil, err
		}
		states[res.NodeID] = res.State
	}
	return states, nil
}

func (s *mongoStorage) ListSchemas(ctx context.Context, name string) ([]storage.Schema, error) {
	coll := s.db.Collection("schemas")
	filter := bson.M{"name": name}
	opts := options.Find().SetSort(bson.D{{Key: "version", Value: -1}})
	cursor, err := coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	schemas := []storage.Schema{}
	if err := cursor.All(ctx, &schemas); err != nil {
		return nil, err
	}
	return schemas, nil
}

func (s *mongoStorage) ListAllSchemas(ctx context.Context) ([]storage.Schema, error) {
	coll := s.db.Collection("schemas")
	pipeline := mongo.Pipeline{
		{{Key: "$sort", Value: bson.D{{Key: "name", Value: 1}, {Key: "version", Value: -1}}}},
		{{Key: "$group", Value: bson.D{
			{Key: "_id", Value: "$name"},
			{Key: "latest", Value: bson.M{"$first": "$$ROOT"}},
		}}},
		{{Key: "$replaceRoot", Value: bson.M{"newRoot": "$latest"}}},
		{{Key: "$sort", Value: bson.D{{Key: "name", Value: 1}}}},
	}

	cursor, err := coll.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	schemas := []storage.Schema{}
	if err := cursor.All(ctx, &schemas); err != nil {
		return nil, err
	}
	return schemas, nil
}

func (s *mongoStorage) GetSchema(ctx context.Context, name string, version int) (storage.Schema, error) {
	coll := s.db.Collection("schemas")
	filter := bson.M{"name": name, "version": version}
	var sc storage.Schema
	err := coll.FindOne(ctx, filter).Decode(&sc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return storage.Schema{}, fmt.Errorf("schema %s version %d not found", name, version)
	}
	return sc, err
}

func (s *mongoStorage) GetLatestSchema(ctx context.Context, name string) (storage.Schema, error) {
	coll := s.db.Collection("schemas")
	filter := bson.M{"name": name}
	opts := options.FindOne().SetSort(bson.D{{Key: "version", Value: -1}})
	var sc storage.Schema
	err := coll.FindOne(ctx, filter, opts).Decode(&sc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return storage.Schema{}, fmt.Errorf("schema %s not found", name)
	}
	return sc, err
}

func (s *mongoStorage) CreateSchema(ctx context.Context, sc storage.Schema) error {
	coll := s.db.Collection("schemas")
	if sc.ID == "" {
		sc.ID = uuid.New().String()
	}
	if sc.CreatedAt.IsZero() {
		sc.CreatedAt = time.Now()
	}
	_, err := coll.InsertOne(ctx, sc)
	return err
}

func (s *mongoStorage) RecordTraceStep(ctx context.Context, workflowID, messageID string, step hermod.TraceStep) error {
	coll := s.db.Collection("message_traces")
	filter := bson.M{"workflow_id": workflowID, "message_id": messageID}

	// The step names its payload; the payload goes in a map keyed by content.
	//
	// This used to push the whole hermod.TraceStep, which carries Before *and*
	// After — the payload chain stored twice, and again undeduped for every
	// step that did not change the message. Two thirds of payload bytes in a
	// realistic trace are byte-identical to another step of the same message,
	// and a document has a 16 MB ceiling to spend them against.
	//
	// Dedup needs no bookkeeping here: the same content produces the same key,
	// so a repeated payload is a repeated $set of the same field.
	stored, key, blob := storage.PackTraceStep(step)

	set := bson.M{}
	if key != "" {
		set["payloads."+key] = blob
	}
	update := bson.M{
		"$push": bson.M{"steps": stored},
		"$setOnInsert": bson.M{
			"id":          uuid.New().String(),
			"workflow_id": workflowID,
			"message_id":  messageID,
			"created_at":  time.Now(),
		},
	}
	if len(set) > 0 {
		update["$set"] = set
	}
	opts := options.UpdateOne().SetUpsert(true)
	_, err := coll.UpdateOne(ctx, filter, update, opts)
	return err
}

func (s *mongoStorage) CreateMessageTrace(ctx context.Context, tr storage.MessageTrace) error {
	coll := s.db.Collection("message_traces")
	if tr.ID == "" {
		tr.ID = uuid.New().String()
	}
	if tr.CreatedAt.IsZero() {
		tr.CreatedAt = time.Now()
	}
	_, err := coll.InsertOne(ctx, tr)
	return err
}

func (s *mongoStorage) GetMessageTrace(ctx context.Context, workflowID, messageID string) (storage.MessageTrace, error) {
	coll := s.db.Collection("message_traces")
	filter := bson.M{"workflow_id": workflowID, "message_id": messageID}
	var doc storage.StoredTrace
	err := coll.FindOne(ctx, filter).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return storage.MessageTrace{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.MessageTrace{}, err
	}
	// Resolves payload keys and rebuilds each step's Before from the one
	// before it. Documents written before dedup keep their maps inline and
	// are read by the same call, so an upgrade needs no backfill.
	return doc.UnpackTrace(), nil
}

func (s *mongoStorage) ListMessageTraces(ctx context.Context, workflowID string, f storage.TraceFilter) ([]storage.MessageTrace, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}

	coll := s.db.Collection("message_traces")
	filter := bson.M{"workflow_id": workflowID}
	// Keyset before skip: a cursor is an index seek, where Skip reads and
	// discards everything ahead of it. Offset stays for callers that page by
	// number.
	if !f.Before.IsZero() {
		filter["created_at"] = bson.M{"$lt": f.Before.UTC()}
	}
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetLimit(int64(limit))
	if f.Offset > 0 {
		opts.SetSkip(int64(f.Offset))
	}
	cursor, err := coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	traces := []storage.MessageTrace{}
	if err := cursor.All(ctx, &traces); err != nil {
		return nil, err
	}
	return traces, nil
}

func (s *mongoStorage) CreateWorkflowVersion(ctx context.Context, v storage.WorkflowVersion) error {
	vhost := "default"
	if wf, err := s.GetWorkflow(ctx, v.WorkflowID); err == nil && wf.VHost != "" {
		vhost = wf.VHost
	}
	nodes, err := nodeclean.ForWrite(ctx, s, vhost, v.WorkflowID, v.Nodes)
	if err != nil {
		return err
	}
	v.Nodes = nodes
	coll := s.db.Collection("workflow_versions")
	_, err = coll.InsertOne(ctx, v)
	return err
}

func (s *mongoStorage) ListWorkflowVersions(ctx context.Context, workflowID string) ([]storage.WorkflowVersion, error) {
	coll := s.db.Collection("workflow_versions")
	filter := ofWorkflow(workflowID)
	// Exclude heavy payload fields (nodes/edges/config) from the listing to keep
	// the response small and fast. Full payloads are available via GetWorkflowVersion.
	opts := options.Find().
		SetSort(bson.D{{Key: "version", Value: -1}}).
		SetProjection(bson.M{"nodes": 0, "edges": 0, "config": 0})
	cursor, err := coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	versions := []storage.WorkflowVersion{}
	if err := cursor.All(ctx, &versions); err != nil {
		return nil, err
	}
	return versions, nil
}

func (s *mongoStorage) GetWorkflowVersion(ctx context.Context, workflowID string, version int) (storage.WorkflowVersion, error) {
	coll := s.db.Collection("workflow_versions")
	filter := ofWorkflow(workflowID)
	filter["version"] = version
	var v storage.WorkflowVersion
	err := coll.FindOne(ctx, filter).Decode(&v)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return v, storage.ErrNotFound
		}
		return v, err
	}
	v.Nodes, _ = nodeclean.Nodes(v.Nodes)
	return v, nil
}

func (s *mongoStorage) CreateOutboxItem(ctx context.Context, item storage.OutboxItem) error {
	coll := s.db.Collection("outbox")
	if item.ID == "" {
		item.ID = uuid.New().String()
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now()
	}
	if item.Status == "" {
		item.Status = "pending"
	}
	_, err := coll.InsertOne(ctx, item)
	return err
}

func (s *mongoStorage) ListOutboxItems(ctx context.Context, status string, limit int) ([]storage.OutboxItem, error) {
	coll := s.db.Collection("outbox")
	filter := bson.M{"status": status}
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}}).SetLimit(int64(limit))
	cursor, err := coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	items := []storage.OutboxItem{}
	if err := cursor.All(ctx, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *mongoStorage) DeleteOutboxItem(ctx context.Context, id string) error {
	coll := s.db.Collection("outbox")
	_, err := coll.DeleteOne(ctx, bson.M{"id": id})
	return err
}

func (s *mongoStorage) UpdateOutboxItem(ctx context.Context, item storage.OutboxItem) error {
	coll := s.db.Collection("outbox")
	filter := bson.M{"id": item.ID}
	update := bson.M{
		"$set": bson.M{
			"attempts":   item.Attempts,
			"last_error": item.LastError,
			"status":     item.Status,
		},
	}
	_, err := coll.UpdateOne(ctx, filter, update)
	return err
}

func (s *mongoStorage) GetLineage(ctx context.Context) ([]storage.LineageEdge, error) {
	// For MongoDB, we'll use the same logic of fetching and mapping
	workflows, _, err := s.ListWorkflows(ctx, storage.CommonFilter{Limit: 1000})
	if err != nil {
		return nil, err
	}

	sources, _, err := s.ListSources(ctx, storage.CommonFilter{Limit: 1000})
	if err != nil {
		return nil, err
	}
	srcMap := make(map[string]storage.Source)
	for _, src := range sources {
		srcMap[src.ID] = src
	}

	sinks, _, err := s.ListSinks(ctx, storage.CommonFilter{Limit: 1000})
	if err != nil {
		return nil, err
	}
	snkMap := make(map[string]storage.Sink)
	for _, snk := range sinks {
		snkMap[snk.ID] = snk
	}

	lineage := []storage.LineageEdge{}
	for _, wf := range workflows {
		wfSources := []storage.Source{}
		wfSinks := []storage.Sink{}

		for _, node := range wf.Nodes {
			switch node.Type {
			case "source":
				if src, ok := srcMap[node.RefID]; ok {
					wfSources = append(wfSources, src)
				}
			case "sink":
				if snk, ok := snkMap[node.RefID]; ok {
					wfSinks = append(wfSinks, snk)
				}
			}
		}

		for _, src := range wfSources {
			for _, snk := range wfSinks {
				lineage = append(lineage, storage.LineageEdge{
					SourceID:     src.ID,
					SourceName:   src.Name,
					SourceType:   src.Type,
					SinkID:       snk.ID,
					SinkName:     snk.Name,
					SinkType:     snk.Type,
					WorkflowID:   wf.ID,
					WorkflowName: wf.Name,
				})
			}
		}
	}

	return lineage, nil
}

func (s *mongoStorage) ListPlugins(ctx context.Context) ([]storage.Plugin, error) {
	return nil, nil
}

func (s *mongoStorage) GetPlugin(ctx context.Context, id string) (storage.Plugin, error) {
	return storage.Plugin{}, nil
}

func (s *mongoStorage) InstallPlugin(ctx context.Context, id string) error {
	return nil
}

func (s *mongoStorage) UninstallPlugin(ctx context.Context, id string) error {
	return nil
}

func (s *mongoStorage) GetDashboardStats(ctx context.Context, vhost string) (storage.DashboardStats, error) {
	var stats storage.DashboardStats

	wfColl := s.db.Collection("workflows")
	srcColl := s.db.Collection("sources")
	snkColl := s.db.Collection("sinks")
	workerColl := s.db.Collection("workers")

	filter := bson.M{}
	if vhost != "" && vhost != "all" {
		filter["vhost"] = vhost
	}

	// Workflows Stats
	wfPipeline := []bson.M{
		{"$match": filter},
		{"$group": bson.M{
			"_id":             nil,
			"totalWorkflows":  bson.M{"$sum": 1},
			"totalProcessed":  bson.M{"$sum": "$total_processed"},
			"totalErrors":     bson.M{"$sum": "$total_errors"},
			"totalLag":        bson.M{"$sum": "$total_lag"},
			"activeWorkflows": bson.M{"$sum": bson.M{"$cond": []any{bson.M{"$eq": []string{"$status", "running"}}, 1, 0}}},
			"failedWorkflows": bson.M{"$sum": bson.M{"$cond": []any{bson.M{"$in": []any{"$status", []string{"failed", "error"}}}, 1, 0}}},
		}},
	}
	wfCursor, err := wfColl.Aggregate(ctx, wfPipeline)
	if err == nil && wfCursor.Next(ctx) {
		var result struct {
			TotalWorkflows  int    `bson:"totalWorkflows"`
			TotalProcessed  uint64 `bson:"totalProcessed"`
			TotalErrors     uint64 `bson:"totalErrors"`
			TotalLag        uint64 `bson:"totalLag"`
			ActiveWorkflows int    `bson:"activeWorkflows"`
			FailedWorkflows int    `bson:"failedWorkflows"`
		}
		if err := wfCursor.Decode(&result); err == nil {
			stats.TotalWorkflows = result.TotalWorkflows
			stats.TotalProcessed = result.TotalProcessed
			stats.TotalErrors = result.TotalErrors
			stats.TotalLag = result.TotalLag
			stats.ActiveWorkflows = result.ActiveWorkflows
			stats.FailedWorkflows = result.FailedWorkflows
		}
		wfCursor.Close(ctx)
	}

	// Sources Stats
	count, _ := srcColl.CountDocuments(ctx, filter)
	stats.TotalSources = int(count)
	activeSrcFilter := bson.M{"status": "running"}
	maps.Copy(activeSrcFilter, filter)
	count, _ = srcColl.CountDocuments(ctx, activeSrcFilter)
	stats.ActiveSources = int(count)

	// Sinks Stats
	count, _ = snkColl.CountDocuments(ctx, filter)
	stats.TotalSinks = int(count)
	activeSnkFilter := bson.M{"status": "running"}
	maps.Copy(activeSnkFilter, filter)
	count, _ = snkColl.CountDocuments(ctx, activeSnkFilter)
	stats.ActiveSinks = int(count)

	// Workers, and the machines behind them. Same window for both: capacity
	// belonging to a worker that has stopped reporting describes a machine that
	// may no longer be there. See DashboardStats for why these are totals.
	activeThreshold := time.Now().Add(-2 * time.Minute)
	onlineWorkers := bson.M{"last_seen": bson.M{"$gt": activeThreshold}}
	count, _ = workerColl.CountDocuments(ctx, onlineWorkers)
	stats.ActiveWorkers = int(count)
	if err := s.readClusterResources(ctx, workerColl, onlineWorkers, &stats); err != nil {
		return stats, err
	}

	return stats, nil
}

// readClusterResources totals the capacity of the online workers.
//
// The CPU fraction is weighted by each worker's core count, and workers that
// report no cores contribute to neither side of it — the same rule the SQL
// backend applies, and for the same reason: a worker on a release from before
// capacity reporting is silent, not idle, and averaging its zero in would make
// the cluster look emptier the more old workers were running.
func (s *mongoStorage) readClusterResources(ctx context.Context, coll *mongo.Collection, match bson.M, stats *storage.DashboardStats) error {
	cursor, err := coll.Aggregate(ctx, []bson.M{
		{"$match": match},
		{"$group": bson.M{
			"_id":        nil,
			"cores":      bson.M{"$sum": bson.M{"$ifNull": []any{"$cpu_cores", 0}}},
			"busyCores":  bson.M{"$sum": bson.M{"$multiply": []any{bson.M{"$ifNull": []any{"$cpu_usage", 0}}, bson.M{"$ifNull": []any{"$cpu_cores", 0}}}}},
			"memTotal":   bson.M{"$sum": bson.M{"$ifNull": []any{"$memory_total_bytes", 0}}},
			"memUsed":    bson.M{"$sum": bson.M{"$ifNull": []any{"$memory_used_bytes", 0}}},
			"storeTotal": bson.M{"$sum": bson.M{"$ifNull": []any{"$storage_total_bytes", 0}}},
			"storeUsed":  bson.M{"$sum": bson.M{"$ifNull": []any{"$storage_used_bytes", 0}}},
		}},
	})
	if err != nil {
		return err
	}
	defer func() { _ = cursor.Close(ctx) }()

	// No online workers means no group, which is an empty cursor rather than a
	// row of zeros — leaving stats at its zero value, which is the right answer.
	if !cursor.Next(ctx) {
		return cursor.Err()
	}
	var agg struct {
		Cores      int64   `bson:"cores"`
		BusyCores  float64 `bson:"busyCores"`
		MemTotal   int64   `bson:"memTotal"`
		MemUsed    int64   `bson:"memUsed"`
		StoreTotal int64   `bson:"storeTotal"`
		StoreUsed  int64   `bson:"storeUsed"`
	}
	if err := cursor.Decode(&agg); err != nil {
		return err
	}

	stats.CPUCores = int(agg.Cores)
	stats.MemoryTotalBytes = agg.MemTotal
	stats.MemoryUsedBytes = agg.MemUsed
	stats.StorageTotalBytes = agg.StoreTotal
	stats.StorageUsedBytes = agg.StoreUsed
	if agg.Cores > 0 {
		stats.CPUUsage = agg.BusyCores / float64(agg.Cores)
	}
	return nil
}

// dashboardSampleDoc is the stored shape of a history point.
//
// The counters are int64 rather than uint64 because BSON has no unsigned
// 64-bit type; the driver would reject a uint64 outright. They are converted
// back at the boundary.
//
// No _id is set, so the driver assigns an ObjectId: 12 bytes and ascending,
// against 36 bytes of random hex for a UUID string. On a collection written
// every five seconds and never read by id, that is both the smaller document
// and the cheaper mandatory index — a random key scatters inserts across the
// whole _id index instead of appending to the end of it.
type dashboardSampleDoc struct {
	VHost           string    `bson:"vhost"`
	Timestamp       time.Time `bson:"timestamp"`
	Throughput      float64   `bson:"throughput"`
	TotalProcessed  int64     `bson:"total_processed"`
	TotalErrors     int64     `bson:"total_errors"`
	TotalLag        int64     `bson:"total_lag"`
	ErrorRate       float64   `bson:"error_rate"`
	AvgLatencyMs    float64   `bson:"avg_latency_ms"`
	ActiveWorkflows int       `bson:"active_workflows"`
	ActiveWorkers   int       `bson:"active_workers"`
}

func (s *mongoStorage) RecordDashboardSample(ctx context.Context, sample storage.DashboardSample) error {
	if sample.Timestamp.IsZero() {
		sample.Timestamp = time.Now().UTC()
	}
	_, err := s.db.Collection("dashboard_history").InsertOne(ctx, dashboardSampleDoc{
		VHost: storage.NormalizeVHost(sample.VHost),
		// Truncated to the second to match the SQL backends; the sampler ticks
		// every five, so finer precision is noise either way.
		Timestamp:       sample.Timestamp.UTC().Truncate(time.Second),
		Throughput:      sample.Throughput,
		TotalProcessed:  int64(sample.TotalProcessed),
		TotalErrors:     int64(sample.TotalErrors),
		TotalLag:        int64(sample.TotalLag),
		ErrorRate:       sample.ErrorRate,
		AvgLatencyMs:    sample.AvgLatencyMs,
		ActiveWorkflows: sample.ActiveWorkflows,
		ActiveWorkers:   sample.ActiveWorkers,
	})
	return err
}

func (s *mongoStorage) GetDashboardHistory(ctx context.Context, vhost string, since time.Time, limit int) ([]storage.DashboardSample, error) {
	if limit <= 0 {
		limit = 500
	}

	filter := bson.M{"vhost": storage.NormalizeVHost(vhost)}
	if !since.IsZero() {
		filter["timestamp"] = bson.M{"$gte": since.UTC()}
	}

	// Newest-first so the limit keeps the recent end of the series; reversed
	// below into the oldest-first order the chart plots.
	opts := options.Find().SetSort(bson.D{{Key: "timestamp", Value: -1}}).SetLimit(int64(limit))
	cursor, err := s.db.Collection("dashboard_history").Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cursor.Close(ctx) }()

	var docs []dashboardSampleDoc
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, err
	}

	results := make([]storage.DashboardSample, 0, len(docs))
	for _, d := range docs {
		results = append(results, storage.DashboardSample{
			Timestamp:       d.Timestamp,
			VHost:           d.VHost,
			Throughput:      d.Throughput,
			TotalProcessed:  uint64(d.TotalProcessed),
			TotalErrors:     uint64(d.TotalErrors),
			TotalLag:        uint64(d.TotalLag),
			ErrorRate:       d.ErrorRate,
			AvgLatencyMs:    d.AvgLatencyMs,
			ActiveWorkflows: d.ActiveWorkflows,
			ActiveWorkers:   d.ActiveWorkers,
		})
	}
	slices.Reverse(results)
	return results, nil
}

func (s *mongoStorage) PurgeDashboardHistory(ctx context.Context, before time.Time) error {
	_, err := s.db.Collection("dashboard_history").DeleteMany(ctx,
		bson.M{"timestamp": bson.M{"$lt": before.UTC()}})
	return err
}
