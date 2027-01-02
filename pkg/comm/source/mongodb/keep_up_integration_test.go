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
	"context"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// readInBackground keeps a Read going, as the engine does, and hands over what
// it returns.
func readInBackground(t *testing.T, src *MongoDBSource) <-chan hermod.Message {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	out, done := make(chan hermod.Message, 10), make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			if msg, err := src.Read(ctx); err == nil {
				out <- msg
			}
		}
	}()
	t.Cleanup(func() { cancel(); <-done; _ = src.Close() })
	return out
}

func savedTime(t *testing.T, src *MongoDBSource) bson.Timestamp {
	t.Helper()
	ts, _ := savedTimestamp(src.GetState())
	return ts
}

func waitForSavedPast(t *testing.T, src *MongoDBSource, past bson.Timestamp) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !savedTime(t, src).After(past) {
		if time.Now().After(deadline) {
			t.Fatalf("the saved place stayed at %v (wanted past %v) while the rest of the server was written to", savedTime(t, src), past)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// A collection nobody writes to, on a server others keep busy. The saved
// place moved only on an acknowledged change, so it stayed where that
// collection last changed while the oplog moved on, and a restart found its
// place gone though nothing had been missed.
func TestAQuietCollectionsSavedPlaceKeepsUp(t *testing.T) {
	uri, db := requireReplicaSet(t)
	for _, tc := range []struct {
		name  string
		acked bool
	}{{"after a change was acknowledged", true}, {"before any change", false}} {
		t.Run(tc.name, func(t *testing.T) {
			coll := "quiet_" + map[bool]string{true: "acked", false: "fresh"}[tc.acked]
			insertDocs(t, uri, db, coll, 1)
			src := NewMongoDBSource(uri, db, coll, true)
			if err := src.init(t.Context()); err != nil {
				t.Fatal(err)
			}
			got := readInBackground(t, src)
			if tc.acked {
				insertDocs(t, uri, db, coll, 1)
				if err := src.Ack(t.Context(), <-got); err != nil {
					t.Fatal(err)
				}
			}
			before := savedTime(t, src)
			time.Sleep(1100 * time.Millisecond) // cluster time counts in seconds
			insertDocs(t, uri, db, "busy", 5)
			waitForSavedPast(t, src, before)
			if _, has := src.GetState()["resume_token"]; has != tc.acked {
				t.Errorf("resume token saved: %v; before any change it must stay absent, since having one means the initial load is over", has)
			}
		})
	}
}

// Keeping up must never pass a change that was read and not yet delivered.
func TestKeepingUpWaitsForUnacknowledgedChanges(t *testing.T) {
	uri, db := requireReplicaSet(t)
	const coll = "pending"
	insertDocs(t, uri, db, coll, 1)
	src := NewMongoDBSource(uri, db, coll, true)
	if err := src.init(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := readInBackground(t, src)
	insertDocs(t, uri, db, coll, 1)
	msg := <-got
	read, _ := tokenTime(src.readToken)
	time.Sleep(1100 * time.Millisecond)
	insertDocs(t, uri, db, "busy", 5)
	time.Sleep(4 * time.Second)
	// At the change's own time is not past it: starting there reads it again.
	if saved := savedTime(t, src); saved.After(read) {
		t.Fatalf("saved place %v passed the unacknowledged change at %v", saved, read)
	}
	restarted := NewMongoDBSource(uri, db, coll, true)
	restarted.SetState(src.GetState())
	again := readInBackground(t, restarted)
	select {
	case m := <-again:
		if m.ID() != msg.ID() {
			t.Fatalf("a restart read %s, want the unacknowledged %s", m.ID(), msg.ID())
		}
	case <-time.After(15 * time.Second):
		t.Fatal("a restart never read the unacknowledged change again")
	}
	if err := src.Ack(t.Context(), msg); err != nil {
		t.Fatal(err)
	}
	waitForSavedPast(t, src, read)
}
