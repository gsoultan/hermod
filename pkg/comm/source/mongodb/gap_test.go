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
	"encoding/hex"
	"errors"
	"fmt"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func token(t *testing.T, data string) bson.Raw {
	t.Helper()
	raw, err := bson.Marshal(bson.D{{Key: "_data", Value: data}})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// The position a gap names has to be one a person can recognise, and the
// token MongoDB hands out is an opaque hex string that starts with the
// change's cluster time.
func TestResumeTokenTime(t *testing.T) {
	// Taken from a MongoDB 7 change stream.
	const issued = "826B30E9C5000000022B042C0100296E5A1004A2EBBA212D994491BE327E6C72D50F9A463C6F7065726174696F6E54797065003C696E736572740046646F63756D656E744B65790046645F696400646B30E9C5F1E85F966C8796C3000004"
	tests := []struct {
		name string
		tok  bson.Raw
		want bson.Timestamp
		ok   bool
	}{
		{"a real token", token(t, issued), bson.Timestamp{T: 0x6B30E9C5, I: 2}, true},
		{"not a timestamp first", token(t, "296B30E9C500000002"), bson.Timestamp{}, false},
		{"cut short", token(t, "826B30E9"), bson.Timestamp{}, false},
		{"not hex", token(t, "zz6B30E9C500000002"), bson.Timestamp{}, false},
		{"empty", nil, bson.Timestamp{}, false},
		{"not bson", bson.Raw{1, 2, 3}, bson.Timestamp{}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := tokenTime(tc.tok)
			if ok != tc.ok || got != tc.want {
				t.Errorf("tokenTime = %v, %v; want %v, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

// Only error 286 means the changes are gone. Anything else is an outage or a
// configuration problem, and calling it a gap would invite a person to give
// up changes that are still there.
func TestOnlyHistoryLostIsAGap(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"history lost", mongo.CommandError{Code: 286, Name: "ChangeStreamHistoryLost"}, true},
		{"wrapped", fmt.Errorf("watch: %w", mongo.CommandError{Code: 286}), true},
		{"not authorised", mongo.CommandError{Code: 13, Message: "not authorized"}, false},
		{"text alone is not enough", errors.New("ChangeStreamHistoryLost"), false},
		{"none", nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := historyLost(tc.err); got != tc.want {
				t.Errorf("historyLost(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

// Going on past an accepted gap replaces the token, which can never be
// resumed from again, with the cluster time reading went on from. A source
// that had a token had already settled its initial load, so losing the token
// must not start one; a source that had none had not finished it.
func TestSkipToReplacesTheLostPosition(t *testing.T) {
	from := bson.Timestamp{T: 200, I: 1}

	streaming := NewMongoDBSource("", "db", "c", true)
	streaming.SetState(map[string]string{"resume_token": hex.EncodeToString(token(t, "826B30E9C500000002"))})
	streaming.skipTo(from)
	if got := streaming.GetState(); got["resume_token"] != "" || got["stream_start_time"] != "200.1" || got["initial_load"] != "done" {
		t.Errorf("state after a streaming source skipped = %v", got)
	}

	loading := NewMongoDBSource("", "db", "c", true)
	loading.SetState(map[string]string{"stream_start_time": "100.1"})
	loading.skipTo(from)
	if got := loading.GetState(); got["stream_start_time"] != "200.1" || got["initial_load"] != "" {
		t.Errorf("state after a loading source skipped = %v", got)
	}
}
