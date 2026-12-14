// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package kinesis

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// TestWriteAnswerReportsTheShardAndSequence: the answer is what PutRecord
// returned, the shard the record went to and its sequence number.
func TestWriteAnswerReportsTheShardAndSequence(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-amz-json-1.1")
		_, _ = w.Write([]byte(`{"ShardId":"shardId-000000000001","SequenceNumber":"4959"}`))
	}))
	t.Cleanup(srv.Close)

	sink, err := NewKinesisSink("us-east-1", "orders", "", "", nil)
	if err != nil {
		t.Fatalf("new sink: %v", err)
	}
	sink.client = kinesis.New(kinesis.Options{
		Region:       "us-east-1",
		BaseEndpoint: aws.String(srv.URL),
		Credentials:  credentials.NewStaticCredentialsProvider("k", "s", ""),
	})

	msg := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(msg) })
	msg.SetID("o-1")
	msg.SetPayload([]byte(`{"n":1}`))

	got, err := sink.WriteAnswer(t.Context(), msg)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if got["shard_id"] != "shardId-000000000001" || got["sequence_number"] != "4959" {
		t.Fatalf("answer = %v, want shard_id and sequence_number from the reply", got)
	}
}
