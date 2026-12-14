// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package s3parquet

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/message"
)

// TestWriteAnswerReportsTheUploadedObject: the answer names the Parquet
// object uploaded and the etag S3 returned for it.
func TestWriteAnswerReportsTheUploadedObject(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("ETag", `"abc123"`)
	}))
	t.Cleanup(srv.Close)
	schema := `{"Tag":"name=parquet_go_root, repetitiontype=REQUIRED","Fields":[` +
		`{"Tag":"name=id, type=BYTE_ARRAY, convertedtype=UTF8, repetitiontype=REQUIRED"}]}`
	sink, err := NewS3ParquetSink(t.Context(), "us-east-1", "lake", "pq/", "k", "s", srv.URL, schema, "", 1)
	if err != nil {
		t.Fatalf("new sink: %v", err)
	}
	t.Cleanup(func() { _ = sink.Close() })

	msg := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(msg) })
	msg.SetID("a")
	msg.SetData("id", "a")

	got, err := sink.WriteAnswer(t.Context(), msg)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	key, _ := got["key"].(string)
	if got["bucket"] != "lake" || !strings.HasPrefix(key, "pq/") || got["etag"] != "abc123" {
		t.Fatalf("answer = %v, want bucket lake, a pq/ key and etag abc123", got)
	}
}
