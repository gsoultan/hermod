// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package oracle

import (
	"context"
	"fmt"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

var (
	_ hermod.AnsweringSink  = (*OracleSink)(nil)
	_ hermod.PreviewingSink = (*OracleSink)(nil)
)

// WriteAnswer writes msg as Write does and returns what the database
// reported: rows_affected, and last_insert_id where the database generated
// one and its driver reports it. It implements hermod.AnsweringSink, for a
// sink node that continues after its write.
func (s *OracleSink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	ctx, result := sqlutil.WithWriteResult(ctx)
	if err := s.Write(ctx, msg); err != nil {
		return nil, err
	}
	return result.Answer(), nil
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *OracleSink) AnswerField() string { return "row" }

// PreviewAnswer is WriteAnswer in a transaction that is rolled back: what the
// database reports for the real statement, with nothing kept. The table must
// already exist; a preview creates, truncates and alters nothing. It
// implements hermod.PreviewingSink.
func (s *OracleSink) PreviewAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	answer, err := s.WriteAnswer(sqlutil.WithPreview(ctx), msg)
	if err != nil {
		return nil, fmt.Errorf("the preview writes into the table as it stands and creates or "+
			"changes none, because Oracle commits DDL at once: %w", err)
	}
	return answer, nil
}
