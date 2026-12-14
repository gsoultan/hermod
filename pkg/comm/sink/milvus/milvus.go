// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package milvus

import (
	"context"
	"fmt"
	"sync"

	"github.com/gsoultan/hermod"
	"github.com/milvus-io/milvus-sdk-go/v2/client"
	"github.com/milvus-io/milvus-sdk-go/v2/entity"
)

// Config represents the Milvus sink configuration.
type Config struct {
	Address        string `json:"address"`
	CollectionName string `json:"collection_name"`
	PartitionName  string `json:"partition_name"`
	VectorColumn   string `json:"vector_column"`
	IDColumn       string `json:"id_column"`
	Username       string `json:"username"`
	Password       string `json:"password"`
}

// Sink implements the hermod.Sink interface for Milvus.
type Sink struct {
	config Config
	client client.Client
	mu     sync.Mutex
}

// NewSink creates a new Milvus sink.
func NewSink(cfg Config) *Sink {
	return &Sink{
		config: cfg,
	}
}

func (s *Sink) init(ctx context.Context) error {
	s.mu.Lock()
	if s.client != nil {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	c, err := client.NewClient(ctx, client.Config{
		Address:  s.config.Address,
		Username: s.config.Username,
		Password: s.config.Password,
	})
	if err != nil {
		return fmt.Errorf("failed to connect to milvus: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil {
		c.Close()
		return nil
	}
	s.client = c
	return nil
}

func (s *Sink) Write(ctx context.Context, msg hermod.Message) error {
	return s.WriteBatch(ctx, []hermod.Message{msg})
}

func (s *Sink) WriteBatch(ctx context.Context, msgs []hermod.Message) error {
	if len(msgs) == 0 {
		return nil
	}

	s.mu.Lock()
	cl := s.client
	s.mu.Unlock()
	if cl == nil {
		if err := s.init(ctx); err != nil {
			return err
		}
		s.mu.Lock()
		cl = s.client
		s.mu.Unlock()
	}

	// Prepare data for columnar insert
	var ids []int64
	var stringIDs []string
	var vectors [][]float32

	isStringID := false

	for _, msg := range msgs {
		data := msg.Data()

		// Map ID
		idVal := msg.ID()
		if s.config.IDColumn != "" {
			if val, ok := data[s.config.IDColumn]; ok {
				idVal = fmt.Sprintf("%v", val)
			}
		}

		// Map Vector
		vecVal, ok := data[s.config.VectorColumn]
		if !ok {
			return fmt.Errorf("vector column %s not found in message", s.config.VectorColumn)
		}

		floatVec := toFloat32Slice(vecVal)
		if floatVec == nil {
			return fmt.Errorf("invalid vector format for column %s", s.config.VectorColumn)
		}

		vectors = append(vectors, floatVec)

		// Handle ID types (Milvus supports Int64 or VarChar)
		var i64 int64
		if _, err := fmt.Sscanf(idVal, "%d", &i64); err == nil {
			ids = append(ids, i64)
		} else {
			isStringID = true
			stringIDs = append(stringIDs, idVal)
		}
	}

	var columns []entity.Column
	if isStringID {
		columns = append(columns, entity.NewColumnVarChar(s.config.IDColumn, stringIDs))
	} else if len(ids) > 0 {
		columns = append(columns, entity.NewColumnInt64(s.config.IDColumn, ids))
	} else {
		columns = append(columns, entity.NewColumnVarChar(s.config.IDColumn, stringIDs))
	}

	columns = append(columns, entity.NewColumnFloatVector(s.config.VectorColumn, len(vectors[0]), vectors))

	keys, err := cl.Insert(ctx, s.config.CollectionName, s.config.PartitionName, columns...)
	if err != nil {
		return err
	}
	reportKeys(ctx, keys)
	return nil
}

func (s *Sink) Ping(ctx context.Context) error {
	s.mu.Lock()
	cl := s.client
	s.mu.Unlock()
	if cl == nil {
		if err := s.init(ctx); err != nil {
			return err
		}
		s.mu.Lock()
		cl = s.client
		s.mu.Unlock()
	}
	// Check if collection exists as a ping
	_, err := cl.HasCollection(ctx, s.config.CollectionName)
	return err
}

func (s *Sink) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil {
		err := s.client.Close()
		s.client = nil
		return err
	}
	return nil
}

func toFloat32Slice(v any) []float32 {
	switch val := v.(type) {
	case []float32:
		return val
	case []float64:
		res := make([]float32, len(val))
		for i, x := range val {
			res[i] = float32(x)
		}
		return res
	case []any:
		res := make([]float32, len(val))
		for i, x := range val {
			switch num := x.(type) {
			case float64:
				res[i] = float32(num)
			case float32:
				res[i] = num
			case int:
				res[i] = float32(num)
			case int64:
				res[i] = float32(num)
			}
		}
		return res
	}
	return nil
}
