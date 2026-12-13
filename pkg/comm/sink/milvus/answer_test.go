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
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/milvus-io/milvus-sdk-go/v2/client"
	"github.com/milvus-io/milvus-sdk-go/v2/entity"
)

// insertOnly is a Milvus client that answers Insert with the primary keys it
// was given, as the server does. Any other call panics on the nil embed.
type insertOnly struct{ client.Client }

func (insertOnly) Insert(_ context.Context, _, _ string, columns ...entity.Column) (entity.Column, error) {
	return columns[0], nil
}

// TestWriteAnswerReportsTheInsertedKey: the answer names the primary key
// Milvus stored and the count it inserted.
func TestWriteAnswerReportsTheInsertedKey(t *testing.T) {
	sink := NewSink(Config{CollectionName: "c", IDColumn: "id", VectorColumn: "vec"})
	sink.client = insertOnly{}

	msg := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(msg) })
	msg.SetID("42")
	msg.SetData("vec", []any{0.5, 0.25})

	got, err := sink.WriteAnswer(t.Context(), msg)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if got["id"] != int64(42) || got["inserted"] != int64(1) {
		t.Fatalf("answer = %v, want id 42 and inserted 1", got)
	}
}
