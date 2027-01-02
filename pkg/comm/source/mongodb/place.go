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
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// savedTimestamp is the cluster time of the place a source's saved state
// resumes from; false when it holds none.
func savedTimestamp(state map[string]string) (bson.Timestamp, bool) {
	if raw, err := hex.DecodeString(state["resume_token"]); err == nil && len(raw) > 0 {
		return tokenTime(raw)
	}
	return parseTimestamp(state["stream_start_time"])
}

// SavedPlace is when the change a source's saved state resumes after was
// made; false when the state holds no place.
func SavedPlace(state map[string]string) (time.Time, bool) {
	ts, ok := savedTimestamp(state)
	if !ok {
		return time.Time{}, false
	}
	return timestampTime(ts), true
}

// keepUp moves the saved place to where a stream that had nothing to hand over
// has read to. Without it the place of a collection nobody writes to stayed
// where it last changed while the oplog moved on, and a restart found it gone.
//
// It waits while a change that was read is not acknowledged: a restart has to
// read that one again. A source that never acknowledged a change moves its
// starting time instead, since having a token is what says the initial load is
// over.
func (m *MongoDBSource) keepUp(token bson.Raw) {
	if len(token) == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.readToken) > 0 && !bytes.Equal(m.readToken, m.lastResumeToken) {
		return
	}
	if len(m.lastResumeToken) > 0 {
		m.lastResumeToken = bytes.Clone(token)
		if len(m.readToken) > 0 {
			m.readToken = m.lastResumeToken
		}
		return
	}
	if ts, ok := tokenTime(token); ok {
		m.streamStart = &ts
	}
}

// Oplog is how far back a server's oplog goes and what makes it drop changes.
type Oplog struct {
	Oldest, Newest time.Time
	// SizeBytes is what it holds, MaxBytes where it starts dropping the
	// oldest; both 0 when the login may not read them.
	SizeBytes, MaxBytes int64
	// MinKeep is how long the server keeps a change whatever the size; 0
	// when it is not set or not readable.
	MinKeep time.Duration
}

// ErrOplogHidden is returned when the server answers but has no oplog to show
// this login: it lacks read on the local database, or reached a mongos.
var ErrOplogHidden = errors.New("the oplog cannot be read")

// codeUnauthorized is the server's answer to a login without the privilege.
const codeUnauthorized = 13

func oplogHidden(err error) bool {
	var se mongo.ServerError
	return errors.Is(err, mongo.ErrNoDocuments) || (errors.As(err, &se) && se.HasErrorCode(codeUnauthorized))
}

// ReadOplog reads it over a connection of its own, closed after. The login
// needs read access to the local database, and through mongos there is none.
func ReadOplog(ctx context.Context, uri string) (Oplog, error) {
	client, err := mongo.Connect(options.Client().ApplyURI(uri).SetAppName("hermod-cdcwatch").
		SetMaxPoolSize(1).SetServerSelectionTimeout(oplogServerWait))
	if err != nil {
		return Oplog{}, err
	}
	defer func() { _ = client.Disconnect(context.WithoutCancel(ctx)) }()
	oldest, err := oplogEnd(ctx, client, 1)
	if oplogHidden(err) {
		return Oplog{}, fmt.Errorf("%w: %w", ErrOplogHidden, err)
	}
	if err != nil {
		return Oplog{}, err
	}
	newest, err := oplogEnd(ctx, client, -1)
	if err != nil {
		return Oplog{}, err
	}
	o := Oplog{Oldest: timestampTime(oldest), Newest: timestampTime(newest)}
	o.SizeBytes, o.MaxBytes = oplogSize(ctx, client)
	o.MinKeep = oplogMinKeep(ctx, client)
	return o, nil
}

// oplogServerWait bounds looking for a server that does not answer.
const oplogServerWait = 5 * time.Second

// oplogSize is what the oplog holds and its cap; zeros when not readable.
func oplogSize(ctx context.Context, client *mongo.Client) (size, limit int64) {
	cur, err := client.Database("local").Collection("oplog.rs").Aggregate(ctx, mongo.Pipeline{
		{{Key: "$collStats", Value: bson.D{{Key: "storageStats", Value: bson.D{}}}}},
		{{Key: "$project", Value: bson.D{{Key: "size", Value: bson.D{{Key: "$toLong", Value: "$storageStats.size"}}},
			{Key: "max", Value: bson.D{{Key: "$toLong", Value: "$storageStats.maxSize"}}}}}},
	})
	if err != nil {
		return 0, 0
	}
	defer func() { _ = cur.Close(ctx) }()
	var row struct {
		Size int64 `bson:"size"`
		Max  int64 `bson:"max"`
	}
	if !cur.Next(ctx) || cur.Decode(&row) != nil {
		return 0, 0
	}
	return row.Size, row.Max
}

// oplogMinKeep is minRetentionHours, when it is set and the login may read it.
func oplogMinKeep(ctx context.Context, client *mongo.Client) time.Duration {
	var status struct {
		Truncation struct {
			Hours float64 `bson:"oplogMinRetentionHours"`
		} `bson:"oplogTruncation"`
	}
	if err := client.Database("admin").RunCommand(ctx, bson.D{{Key: "serverStatus", Value: 1}}).Decode(&status); err != nil {
		return 0
	}
	return time.Duration(status.Truncation.Hours * float64(time.Hour))
}
