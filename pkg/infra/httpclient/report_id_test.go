// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package httpclient

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/gsoultan/hermod"
)

func jsonReply(body string) *http.Response {
	return &http.Response{Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

// TestReportIDFindsANestedID: the id is read at the path given, so one
// helper serves {"id":...} and {"data":{"id":...}} replies alike.
func TestReportIDFindsANestedID(t *testing.T) {
	got, err := hermod.WriteReporting(t.Context(), nil, func(ctx context.Context, _ hermod.Message) error {
		resp := jsonReply(`{"data":{"id":"1790","text":"hi"}}`)
		defer resp.Body.Close()
		ReportID(ctx, resp, "post_id", "data", "id")
		return nil
	})
	if err != nil || got["post_id"] != "1790" {
		t.Fatalf("answer = %v (%v), want post_id 1790", got, err)
	}
}

// TestReportIDLeavesAMissingIDOut: a reply without the id reports nothing
// rather than a null the next step would mistake for an answer.
func TestReportIDLeavesAMissingIDOut(t *testing.T) {
	got, _ := hermod.WriteReporting(t.Context(), nil, func(ctx context.Context, _ hermod.Message) error {
		for _, body := range []string{`{"ok":true}`, `not json`} {
			resp := jsonReply(body)
			ReportID(ctx, resp, "post_id", "id")
			_ = resp.Body.Close()
		}
		return nil
	})
	if len(got) != 0 {
		t.Fatalf("answer = %v, want nothing", got)
	}
}

// TestReportIDWithoutASlotReadsNothing: on a plain write the body is left
// unread, so an unchained sink pays nothing for the feature.
func TestReportIDWithoutASlotReadsNothing(t *testing.T) {
	body := &countingReader{r: strings.NewReader(`{"id":"1"}`)}
	ReportID(t.Context(), &http.Response{Body: io.NopCloser(body)}, "post_id", "id")
	if body.n != 0 {
		t.Fatalf("read %d bytes of the reply with no answer asked for", body.n)
	}
}

type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}
