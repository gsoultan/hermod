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
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/gsoultan/hermod/internal/storage"
)

const aiSettingsCollection = "ai_settings"

// aiSettingsDoc is the stored settings; _id is the vhost. The connections and
// the rule are kept as JSON, as the SQL store keeps them, so that a new
// setting needs no change here.
type aiSettingsDoc struct {
	VHost     string    `bson:"_id"`
	Spec      string    `bson:"spec"`
	Revision  int64     `bson:"revision"`
	UpdatedBy string    `bson:"updated_by"`
	UpdatedAt time.Time `bson:"updated_at"`
}

func (s *mongoStorage) GetAISettings(ctx context.Context, vhost string) (storage.AISettings, error) {
	var d aiSettingsDoc
	err := s.db.Collection(aiSettingsCollection).FindOne(ctx, bson.M{"_id": vhost}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return storage.AISettings{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.AISettings{}, fmt.Errorf("reading the AI settings of vhost %q: %w", vhost, err)
	}
	out := storage.AISettings{VHost: d.VHost, Revision: d.Revision, UpdatedBy: d.UpdatedBy, UpdatedAt: d.UpdatedAt}
	if err := json.Unmarshal([]byte(d.Spec), &out.Settings); err != nil {
		return storage.AISettings{}, fmt.Errorf("the AI settings of vhost %q are unreadable: %w", vhost, err)
	}
	return out, nil
}

// PutAISettings replaces the document only at the revision the caller read.
func (s *mongoStorage) PutAISettings(ctx context.Context, a storage.AISettings) error {
	if err := storage.ValidateAISettings(a); err != nil {
		return err
	}
	raw, err := json.Marshal(a.Settings)
	if err != nil {
		return fmt.Errorf("encoding the AI settings of vhost %q: %w", a.VHost, err)
	}
	d := aiSettingsDoc{VHost: a.VHost, Spec: string(raw), Revision: a.Revision + 1, UpdatedBy: a.UpdatedBy, UpdatedAt: time.Now().UTC()}
	coll := s.db.Collection(aiSettingsCollection)
	if a.Revision == 0 {
		_, err := coll.InsertOne(ctx, d)
		if mongo.IsDuplicateKeyError(err) {
			return storage.ErrAISettingsConflict
		}
		if err != nil {
			return fmt.Errorf("saving the AI settings of vhost %q: %w", a.VHost, err)
		}
		return nil
	}
	res, err := coll.ReplaceOne(ctx, bson.M{"_id": a.VHost, "revision": a.Revision}, d)
	if err != nil {
		return fmt.Errorf("saving the AI settings of vhost %q: %w", a.VHost, err)
	}
	if res.MatchedCount == 0 {
		return storage.ErrAISettingsConflict
	}
	return nil
}

func (s *mongoStorage) DeleteAISettings(ctx context.Context, vhost string) error {
	if _, err := s.db.Collection(aiSettingsCollection).DeleteOne(ctx, bson.M{"_id": vhost}); err != nil {
		return fmt.Errorf("deleting the AI settings of vhost %q: %w", vhost, err)
	}
	return nil
}
