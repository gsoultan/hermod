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
	"fmt"
	"strconv"
	"strings"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/sink/milvus"
	"github.com/gsoultan/hermod/pkg/comm/sink/pinecone"
)

// newMilvusSink builds a Milvus sink from the keys MilvusSinkConfig saves.
// It dials nothing: the client connects on the first write.
func newMilvusSink(cfg hermod.StringMap) hermod.Sink {
	return milvus.NewSink(milvus.Config{
		Address:        cfg["address"],
		CollectionName: cfg["collection_name"],
		PartitionName:  cfg["partition_name"],
		VectorColumn:   cfg["vector_column"],
		IDColumn:       cfg["id_column"],
		Username:       cfg["username"],
		Password:       cfg["password"],
	})
}

// newPineconeSink builds a Pinecone sink from the keys PineconeSinkConfig
// saves. An empty dimension is left to the index; one that is not a whole
// number is refused here rather than at the first write.
func newPineconeSink(cfg hermod.StringMap) (hermod.Sink, error) {
	dimension := 0
	if raw := strings.TrimSpace(cfg["dimension"]); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("pinecone sink: dimension %q is not a whole number", raw)
		}
		dimension = n
	}
	return pinecone.NewSink(pinecone.Config{
		APIKey:      cfg["api_key"],
		Environment: cfg["environment"],
		IndexName:   cfg["index_name"],
		Namespace:   cfg["namespace"],
		Dimension:   dimension,
	}), nil
}
