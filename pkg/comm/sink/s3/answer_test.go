// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package s3

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/message"
)

// TestWriteAnswerReportsTheStoredObject: the answer names the object S3
// stored, with the etag and version the server returned.
func TestWriteAnswerReportsTheStoredObject(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("ETag", `"9b2cf535f27731c974343645a3985328"`)
		w.Header().Set("x-amz-version-id", "v7")
	}))
	t.Cleanup(srv.Close)
	sink, err := NewS3Sink(t.Context(), "us-east-1", "orders", "in/", "k", "s", srv.URL, nil, ".json", "", true)
	if err != nil {
		t.Fatalf("new sink: %v", err)
	}

	msg := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(msg) })
	msg.SetID("o-1")
	msg.SetPayload([]byte(`{"n":1}`))

	got, err := sink.WriteAnswer(t.Context(), msg)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	key, _ := got["key"].(string)
	if got["bucket"] != "orders" || !strings.HasPrefix(key, "in/o-1") ||
		got["etag"] != "9b2cf535f27731c974343645a3985328" || got["version_id"] != "v7" || got["size"] != int64(7) {
		t.Fatalf("answer = %v, want bucket, key, etag, version_id and size", got)
	}
}
