// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package file

import (
	"path/filepath"
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/message"
)

// TestWriteAnswerReportsThePathAndSize: the answer says where the line went
// and how many bytes were appended, newline included.
func TestWriteAnswerReportsThePathAndSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.jsonl")
	sink, err := NewFileSink(path, nil)
	if err != nil {
		t.Fatalf("new sink: %v", err)
	}
	t.Cleanup(func() { _ = sink.Close() })

	msg := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(msg) })
	msg.SetPayload([]byte(`{"n":1}`))

	got, err := sink.WriteAnswer(t.Context(), msg)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if got["path"] != path || got["size"] != int64(8) {
		t.Fatalf("answer = %v, want path %s and size 8", got, path)
	}
}
