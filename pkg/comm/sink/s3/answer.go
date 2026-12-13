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
	"context"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/gsoultan/hermod"
)

var _ hermod.AnsweringSink = (*S3Sink)(nil)

// WriteAnswer writes msg as Write does and returns the bucket, key, etag and size of
// the object, and its version_id when the bucket is versioned.
// It implements hermod.AnsweringSink, for a sink node that continues after
// its write.
func (s *S3Sink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	return hermod.WriteReporting(ctx, msg, s.Write)
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *S3Sink) AnswerField() string { return "object" }

// reportObject records where PutObject stored the object.
func reportObject(ctx context.Context, bucket, key string, size int64, out *s3.PutObjectOutput) {
	answer := hermod.AnswerTo(ctx)
	if answer == nil || out == nil {
		return
	}
	answer.Set("bucket", bucket)
	answer.Set("key", key)
	answer.Set("size", size)
	answer.Set("etag", strings.Trim(aws.ToString(out.ETag), `"`))
	if v := aws.ToString(out.VersionId); v != "" {
		answer.Set("version_id", v)
	}
}
