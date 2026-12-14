// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package factory

import (
	"testing"

	"github.com/gsoultan/hermod"
)

// TestCreateSink_VectorStores builds the Milvus and Pinecone sinks from the
// keys their forms save.
//
// Neither kind had a case here: the editor offered Milvus, and saving a
// workflow with it failed at start with "unsupported sink type: milvus".
// Both sinks also answer with what they wrote, so a workflow can continue
// after them.
func TestCreateSink_VectorStores(t *testing.T) {
	for _, tc := range []struct {
		kind string
		cfg  hermod.StringMap
	}{
		{"milvus", hermod.StringMap{
			"address": "localhost:19530", "collection_name": "docs", "partition_name": "p1",
			"vector_column": "embedding", "id_column": "id", "username": "u", "password": "p",
		}},
		{"pinecone", hermod.StringMap{
			"api_key": "k", "environment": "us-east1-gcp", "index_name": "docs",
			"namespace": "ns", "dimension": "1536",
		}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			snk, err := CreateSink(SinkConfig{ID: "s1", Type: tc.kind, Config: tc.cfg})
			if err != nil {
				t.Fatalf("CreateSink(%s): %v", tc.kind, err)
			}
			t.Cleanup(func() { _ = snk.Close() })
			if _, ok := hermod.AnswererOf(snk); !ok {
				t.Errorf("%s does not answer, so a workflow cannot continue after it", tc.kind)
			}
		})
	}
}

func TestCreateSink_PineconeRefusesADimensionThatIsNotANumber(t *testing.T) {
	_, err := CreateSink(SinkConfig{ID: "s1", Type: "pinecone", Config: hermod.StringMap{
		"api_key": "k", "environment": "e", "index_name": "i", "dimension": "wide",
	}})
	if err == nil {
		t.Fatal("CreateSink accepted a dimension that is not a number")
	}
}
