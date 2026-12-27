// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

//go:build integration

package mongodb

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// maxRollableOplog is the largest oplog these tests will fill to make it drop
// a position. Start the replica set with --oplogSize 1.
const maxRollableOplog = 64 << 20

// rollOplog writes until the server has dropped every oplog entry up to and
// including past.
func rollOplog(t *testing.T, uri, db string, past bson.Timestamp) {
	t.Helper()
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Disconnect(context.Background()) }()

	var stats struct {
		MaxSize int64 `bson:"maxSize"`
	}
	if err := client.Database("local").RunCommand(t.Context(),
		bson.D{{Key: "collStats", Value: "oplog.rs"}}).Decode(&stats); err != nil {
		t.Fatalf("read the oplog's size: %v", err)
	}
	if stats.MaxSize > maxRollableOplog {
		if os.Getenv("GITHUB_ACTIONS") == "true" {
			t.Fatalf("the replica set's oplog is %d MB; start it with --oplogSize 1 so this test can roll it", stats.MaxSize>>20)
		}
		t.Skipf("the oplog is %d MB; start mongod with --oplogSize 1 to run this", stats.MaxSize>>20)
	}

	pad := bytes.Repeat([]byte("x"), 1<<20)
	// The server cuts the oplog about once a minute, however full it is.
	deadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		for range 8 {
			if _, err := client.Database(db).Collection("filler").InsertOne(t.Context(), bson.M{"pad": pad}); err != nil {
				t.Fatalf("fill the oplog: %v", err)
			}
		}
		oldest, err := oldestOplog(t.Context(), client)
		if err != nil {
			t.Fatal(err)
		}
		if oldest.After(past) {
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("the oplog still holds %v after two minutes of writes", past)
}

func readGap(t *testing.T, src *MongoDBSource) *hermod.ChangesMissing {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	msg, err := src.Read(ctx)
	var gap *hermod.ChangesMissing
	if !errors.As(err, &gap) {
		t.Fatalf("Read = %v, %v; want ChangesMissing: the position is no longer in the oplog", msg, err)
	}
	return gap
}

// A flow stopped for longer than the oplog reaches back used to fail with
// error 286 on every read, reported as a source that would not reconnect and
// retried for ever: nobody was told that changes were gone, and there was no
// way on except deleting the source's state by hand.
func TestAStoppedFlowReportsChangesTheOplogDropped(t *testing.T) {
	uri, db := requireReplicaSet(t)
	const coll = "orders"
	ctx, cancel := context.WithTimeout(t.Context(), 170*time.Second)
	defer cancel()

	first := NewMongoDBSource(uri, db, coll, true)
	if err := first.init(ctx); err != nil {
		t.Fatal(err)
	}
	insertDocs(t, uri, db, coll, 1)
	msg, err := first.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Ack(ctx, msg); err != nil {
		t.Fatal(err)
	}
	state := first.GetState()
	last, ok := tokenTime(first.lastResumeToken)
	_ = first.Close()
	if !ok {
		t.Fatal("the server's resume token carries no cluster time")
	}

	insertDocs(t, uri, db, coll, 3) // while stopped; the oplog drops these
	rollOplog(t, uri, db, last)

	second := NewMongoDBSource(uri, db, coll, true)
	second.SetState(state)
	gap := readGap(t, second)
	if gap.Engine != "mongodb" || gap.Table != coll || gap.LastRead != timestampText(last) {
		t.Errorf("gap = %+v; want engine mongodb, table %s, last read %s", gap, coll, timestampText(last))
	}
	if gap.LastReadAt.IsZero() || !gap.OldestKeptAt.After(gap.LastReadAt) && !gap.OldestKeptAt.Equal(gap.LastReadAt) {
		t.Errorf("gap times = %v to %v; want when the last read and oldest kept changes were made", gap.LastReadAt, gap.OldestKeptAt)
	}
	// The oplog keeps moving while a person decides, so the gap is known by
	// where reading stopped. Known by what is left, it would alert again on
	// every tick and the choice would never match.
	if gap.Key() != gap.LastRead {
		t.Errorf("the gap's key is %q, want the last position read, %q", gap.Key(), gap.LastRead)
	}
	_ = second.Close()

	// Accepted: go on from the oldest change the server still has, and leave
	// a position that a later restart can resume from.
	insertDocs(t, uri, db, coll, 1)
	third := NewMongoDBSource(uri, db, coll, true)
	third.SetState(state)
	third.SetAcceptedGap(gap.Key())
	t.Cleanup(func() { _ = third.Close() })
	msg, err = third.Read(ctx)
	if err != nil {
		t.Fatalf("after accepting the gap: %v", err)
	}
	if msg.Operation() != hermod.OpCreate {
		t.Errorf("after accepting the gap the first message is %v, want the insert made after it", msg.Operation())
	}
	if st := third.GetState(); st["resume_token"] != "" || st["stream_start_time"] == "" {
		t.Errorf("state before the first acknowledgement = %v; want the new start and not the lost token", st)
	}

	// Accepting one gap does not accept another. 1970 is gone from every oplog.
	other := NewMongoDBSource(uri, db, coll, true)
	other.SetState(map[string]string{"stream_start_time": "1.1"})
	other.SetAcceptedGap(gap.Key())
	t.Cleanup(func() { _ = other.Close() })
	if g := readGap(t, other); g.LastRead != "1.1" || g.Key() == gap.Key() {
		t.Errorf("another gap = %+v; want its own, after 1.1", g)
	}
}
