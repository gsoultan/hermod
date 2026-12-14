// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package elasticsearch

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// fakeCluster answers every request as Elasticsearch would answer an index
// call, with the product header the client insists on.
func fakeCluster(t *testing.T, body string) *ElasticsearchSink {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	sink, err := NewElasticsearchSink([]string{srv.URL}, "", "", "", "orders", nil)
	if err != nil {
		t.Fatalf("new sink: %v", err)
	}
	return sink
}

func esMessage(t *testing.T, id string, op hermod.Operation) hermod.Message {
	t.Helper()
	m := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(m) })
	m.SetID(id)
	m.SetOperation(op)
	m.SetPayload([]byte(`{"total":12}`))
	return m
}

// TestWriteAnswerReportsTheIndexReply: the answer is what the cluster said
// about the document, its id, version and whether it was created or updated.
func TestWriteAnswerReportsTheIndexReply(t *testing.T) {
	sink := fakeCluster(t, `{"_index":"orders","_id":"o-1","_version":3,"result":"updated","_seq_no":7}`)

	got, err := sink.WriteAnswer(t.Context(), esMessage(t, "o-1", hermod.OpUpdate))
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	want := map[string]any{"id": "o-1", "index": "orders", "version": int64(3), "result": "updated"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("answer[%q] = %#v, want %#v (answer %v)", k, got[k], v, got)
		}
	}
}

// TestWriteAnswerSurvivesAnOddReply: a reply the sink cannot decode does not
// turn a write the cluster accepted into a failure.
func TestWriteAnswerSurvivesAnOddReply(t *testing.T) {
	sink := fakeCluster(t, `not json`)
	if _, err := sink.WriteAnswer(t.Context(), esMessage(t, "o-2", hermod.OpCreate)); err != nil {
		t.Fatalf("write: %v", err)
	}
}
