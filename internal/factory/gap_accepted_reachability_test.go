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

package factory

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// The choice made on the flow page is saved as gap_accepted_lsn in the
// source's config. A factory that does not hand it over leaves the flow
// stopped on a gap its owner has already accepted.
func TestAnAcceptedGapReachesTheMongoDBSource(t *testing.T) {
	uri := os.Getenv("MONGODB_RS_URI")
	if uri == "" || os.Getenv("HERMOD_INTEGRATION") != "1" {
		t.Skip("integration: set HERMOD_INTEGRATION=1 and MONGODB_RS_URI to run")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	db := fmt.Sprintf("hermod_gap_%d", time.Now().UnixNano())
	t.Cleanup(func() { _ = client.Database(db).Drop(context.Background()) })

	// A position from 1970: gone from any oplog that has ever dropped an entry.
	const lost = "1.1"
	read := func(accepted string) error {
		src, err := CreateSource(SourceConfig{Type: "mongodb", Config: map[string]string{
			"uri": uri, "database": db, "collection": "orders", "use_cdc": "true", "gap_accepted_lsn": accepted,
		}})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = src.Close() }()
		src.(hermod.Stateful).SetState(map[string]string{"stream_start_time": lost})
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		_, err = src.Read(ctx)
		return err
	}

	pad := bytes.Repeat([]byte("x"), 1<<20)
	deadline := time.Now().Add(120 * time.Second)
	for err = read(""); !errors.Is(err, hermod.ErrChangesMissing); err = read("") {
		if time.Now().After(deadline) {
			t.Fatalf("Read = %v; want ChangesMissing. Start the replica set with --oplogSize 1", err)
		}
		for range 8 {
			if _, err := client.Database(db).Collection("filler").InsertOne(t.Context(), bson.M{"pad": pad}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := read(lost); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Read after accepting the gap = %v; want it to wait for the next change", err)
	}
}
