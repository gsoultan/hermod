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
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gsoultan/hermod"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// codeHistoryLost is ChangeStreamHistoryLost: the position a change stream
// was asked to resume from is no longer in the oplog.
const codeHistoryLost = 286

// The server cuts the oplog in bursts, once a minute or so, and during one its
// oldest entry is gone again within milliseconds. An accepted gap waits such a
// burst out instead of failing on it; both together bound the wait to 5s.
const (
	skipAttempts = 25
	skipWait     = 200 * time.Millisecond
)

func historyLost(err error) bool {
	var se mongo.ServerError
	return errors.As(err, &se) && se.HasErrorCode(codeHistoryLost)
}

// tokenTime is the cluster time of the change a resume token stands for. A
// token is {_data: <hex>}, whose first value is that time: a type byte (0x82)
// followed by its seconds and its counter, both big-endian.
func tokenTime(token bson.Raw) (bson.Timestamp, bool) {
	val, err := token.LookupErr("_data")
	if err != nil {
		return bson.Timestamp{}, false
	}
	data, ok := val.StringValueOK()
	if !ok || len(data) < 18 {
		return bson.Timestamp{}, false
	}
	b, err := hex.DecodeString(data[:18])
	if err != nil || b[0] != 0x82 {
		return bson.Timestamp{}, false
	}
	t, i := uint32(0), uint32(0)
	for _, c := range b[1:5] {
		t = t<<8 | uint32(c)
	}
	for _, c := range b[5:9] {
		i = i<<8 | uint32(c)
	}
	return bson.Timestamp{T: t, I: i}, true
}

// timestampText writes a cluster time as the source's state does.
func timestampText(ts bson.Timestamp) string {
	return fmt.Sprintf("%d.%d", ts.T, ts.I)
}

func parseTimestamp(s string) (bson.Timestamp, bool) {
	var ts bson.Timestamp
	if _, err := fmt.Sscanf(s, "%d.%d", &ts.T, &ts.I); err != nil || ts.T == 0 {
		return bson.Timestamp{}, false
	}
	return ts, true
}

func timestampTime(ts bson.Timestamp) time.Time {
	return time.Unix(int64(ts.T), 0).UTC()
}

// oldestOplog is the time of the oldest change the server still keeps.
func oldestOplog(ctx context.Context, client *mongo.Client) (bson.Timestamp, error) {
	return oplogEnd(ctx, client, 1)
}

// oplogEnd is the time of the oplog's oldest entry (order 1) or newest (-1).
func oplogEnd(ctx context.Context, client *mongo.Client, order int) (bson.Timestamp, error) {
	var entry struct {
		TS bson.Timestamp `bson:"ts"`
	}
	err := client.Database("local").Collection("oplog.rs").
		FindOne(ctx, bson.D{}, options.FindOne().
			SetSort(bson.D{{Key: "$natural", Value: order}}).
			SetProjection(bson.D{{Key: "ts", Value: 1}})).
		Decode(&entry)
	return entry.TS, err
}

// lostPosition is where a stream that cannot be resumed was asked to start.
type lostPosition struct {
	text string
	at   time.Time
}

// lostAt names a lost position by its cluster time, which stays the same
// across restarts and means something to a person. A token whose time cannot
// be read is named by the token itself.
func lostAt(token bson.Raw, start *bson.Timestamp) lostPosition {
	if len(token) == 0 && start != nil {
		return lostPosition{text: timestampText(*start), at: timestampTime(*start)}
	}
	if ts, ok := tokenTime(token); ok {
		return lostPosition{text: timestampText(ts), at: timestampTime(ts)}
	}
	return lostPosition{text: hex.EncodeToString(token)}
}

// changesMissing describes the gap after lost. The oldest entry of the oplog
// can only be read with access to the local database, and not at all through
// mongos; without it reading can only go on from now, which is what the gap
// then says.
func (m *MongoDBSource) changesMissing(ctx context.Context, client *mongo.Client, lost lostPosition) error {
	gap := &hermod.ChangesMissing{
		Engine:     "mongodb",
		Table:      m.collection,
		LastRead:   lost.text,
		LastReadAt: lost.at,
		Cause:      "MongoDB's oplog no longer reaches back to them",
		// The oldest entry moves on while a person decides, so the gap is
		// known by where reading stopped.
		Accept: lost.text,
	}
	from, exact, err := resumableFrom(ctx, client)
	if err != nil {
		return fmt.Errorf("the change stream's position is no longer in the oplog, and where the oplog starts could not be read: %w", err)
	}
	gap.OldestKept, gap.OldestKeptAt = timestampText(from), timestampTime(from)
	if !exact {
		gap.Cause += " (Hermod may not read the oplog's oldest entry on this server, so continuing starts from now)"
	}
	return gap
}

// resumableFrom is the earliest time a new stream can start from: the oldest
// oplog entry, or, when that cannot be read, the current cluster time.
func resumableFrom(ctx context.Context, client *mongo.Client) (from bson.Timestamp, exact bool, err error) {
	oldest, oplogErr := oldestOplog(ctx, client)
	if oplogErr == nil {
		return oldest, true, nil
	}
	now, err := clusterTime(ctx, client)
	if err != nil {
		return bson.Timestamp{}, false, errors.Join(oplogErr, err)
	}
	return now, false, nil
}

// openAt opens the change stream, or says that changes are missing when the
// position it should resume from is gone. Once a person has accepted that
// gap, it goes on from the oldest change still kept.
func (m *MongoDBSource) openAt(ctx context.Context, client *mongo.Client, opts *options.ChangeStreamOptionsBuilder, token bson.Raw, start *bson.Timestamp) (*mongo.ChangeStream, error) {
	stream, err := m.watch(ctx, client, opts)
	if !historyLost(err) || (len(token) == 0 && start == nil) {
		return stream, err
	}
	lost := lostAt(token, start)
	m.mu.Lock()
	accepted := m.acceptedGap
	m.mu.Unlock()
	if accepted == "" || accepted != lost.text {
		return nil, m.changesMissing(ctx, client, lost)
	}

	for range skipAttempts {
		from, _, ferr := resumableFrom(ctx, client)
		if ferr != nil {
			return nil, fmt.Errorf("find where to continue after the accepted gap: %w", ferr)
		}
		stream, err = m.watch(ctx, client, options.ChangeStream().SetStartAtOperationTime(&from))
		if err == nil {
			m.skipTo(from)
			m.log("WARN", "Continuing past missing changes, as a person accepted the gap",
				"last_read", lost.text, "continuing_from", timestampText(from))
			return stream, nil
		}
		if !historyLost(err) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(skipWait):
		}
	}
	return nil, err
}

// skipTo replaces a position that can never be resumed again with the cluster
// time reading went on from.
//
// A source that had acknowledged a change does not start an initial load, and
// having had a token is all that said so; it is written down before the token
// goes. One that had none had not finished loading, and still loads.
func (m *MongoDBSource) skipTo(from bson.Timestamp) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.lastResumeToken) > 0 {
		m.initialLoadComplete = true
	}
	m.lastResumeToken, m.readToken = nil, nil
	m.streamStart = &from
}

// SetAcceptedGap records the lost position (as the gap reported it) a person
// agreed to continue past. A later gap, after a newer position, is reported
// again.
func (m *MongoDBSource) SetAcceptedGap(pos string) {
	m.mu.Lock()
	m.acceptedGap = strings.TrimSpace(pos)
	m.mu.Unlock()
}
