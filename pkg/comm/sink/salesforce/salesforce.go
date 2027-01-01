// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package salesforce

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
)

// SalesforceSink implements the hermod.Sink interface for Salesforce Bulk API 2.0.
type SalesforceSink struct {
	instanceURL   string
	accessToken   string
	clientID      string
	clientSecret  string
	username      string
	password      string
	securityToken string
	object        string
	operation     string // insert, update, upsert, delete
	externalID    string // for upsert

	client *http.Client
	mu     sync.RWMutex
}

type authResponse struct {
	AccessToken string `json:"access_token"`
	InstanceURL string `json:"instance_url"`
}

func NewSalesforceSink(clientID, clientSecret, username, password, securityToken, object, operation, externalID string) *SalesforceSink {
	return &SalesforceSink{
		clientID:      clientID,
		clientSecret:  clientSecret,
		username:      username,
		password:      password,
		securityToken: securityToken,
		object:        object,
		operation:     operation,
		externalID:    externalID,
		client:        &http.Client{Timeout: 30 * time.Second},
	}
}

func (s *SalesforceSink) authenticate(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	endpoint := "https://login.salesforce.com/services/oauth2/token"
	if strings.Contains(s.username, ".sandbox") {
		endpoint = "https://test.salesforce.com/services/oauth2/token"
	}

	payload := fmt.Sprintf("grant_type=password&client_id=%s&client_secret=%s&username=%s&password=%s%s",
		s.clientID, s.clientSecret, s.username, s.password, s.securityToken)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("salesforce auth failed (%d): %s", resp.StatusCode, string(body))
	}

	var auth authResponse
	if err := json.NewDecoder(resp.Body).Decode(&auth); err != nil {
		return err
	}

	s.accessToken = auth.AccessToken
	s.instanceURL = auth.InstanceURL
	return nil
}

func (s *SalesforceSink) Write(ctx context.Context, msg hermod.Message) error {
	if msg == nil {
		return nil
	}

	if s.accessToken == "" {
		if err := s.authenticate(ctx); err != nil {
			return err
		}
	}

	return s.writeRecord(ctx, msg)
}

func (s *SalesforceSink) writeRecord(ctx context.Context, msg hermod.Message) error {
	data := msg.Data()
	s.mu.RLock()
	instanceURL := s.instanceURL
	accessToken := s.accessToken
	s.mu.RUnlock()

	// REST API SObject endpoint
	url := fmt.Sprintf("%s/services/data/v59.0/sobjects/%s", instanceURL, s.object)
	method := "POST"

	switch s.operation {
	case "update", "upsert":
		idVal := evaluator.GetMsgValByPath(msg, "Id")
		if idVal == nil {
			idVal = evaluator.GetMsgValByPath(msg, "after.Id")
		}
		id, _ := idVal.(string)

		if s.operation == "upsert" && s.externalID != "" {
			extVal := fmt.Sprintf("%v", evaluator.GetMsgValByPath(msg, s.externalID))
			if extVal != "" && extVal != "<nil>" {
				url = fmt.Sprintf("%s/services/data/v59.0/sobjects/%s/%s/%s", instanceURL, s.object, s.externalID, extVal)
				method = "PATCH"
				delete(data, s.externalID)
			}
		} else if id != "" {
			url = fmt.Sprintf("%s/services/data/v59.0/sobjects/%s/%s", instanceURL, s.object, id)
			method = "PATCH"
			// The record is named by the URL; Salesforce refuses a body that
			// repeats its id. data is msg's copy, so the message keeps it.
			delete(data, "Id")
		}
	case "delete":
		idVal := evaluator.GetMsgValByPath(msg, "Id")
		if idVal == nil {
			idVal = evaluator.GetMsgValByPath(msg, "before.Id")
		}
		id, _ := idVal.(string)

		if id != "" {
			url = fmt.Sprintf("%s/services/data/v59.0/sobjects/%s/%s", instanceURL, s.object, id)
			method = "DELETE"
			data = nil
		}
	}

	var body io.Reader
	if data != nil {
		jsonData, _ := json.Marshal(data)
		body = bytes.NewReader(jsonData)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		// Token expired, re-auth and retry once
		if err := s.authenticate(ctx); err != nil {
			return err
		}
		return s.writeRecord(ctx, msg)
	}

	if resp.StatusCode >= 400 {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("salesforce api error (%d): %s", resp.StatusCode, string(respBody))
	}

	reportSaved(ctx, resp)
	return nil
}

func (s *SalesforceSink) WriteBatch(ctx context.Context, msgs []hermod.Message) error {
	if len(msgs) == 0 {
		return nil
	}

	if s.accessToken == "" {
		if err := s.authenticate(ctx); err != nil {
			return err
		}
	}

	// 1. Create Job
	jobID, err := s.createJob(ctx)
	if err != nil {
		return err
	}

	// 2. Upload Data (CSV format is best for Bulk 2.0)
	if err := s.uploadJobData(ctx, jobID, msgs); err != nil {
		return err
	}

	// 3. Close Job
	return s.closeJob(ctx, jobID)
}

func (s *SalesforceSink) createJob(ctx context.Context) (string, error) {
	s.mu.RLock()
	url := s.instanceURL + "/services/data/v59.0/jobs/ingest"
	accessToken := s.accessToken
	s.mu.RUnlock()

	jobSpec := map[string]string{
		"object":      s.object,
		"contentType": "CSV",
		"operation":   s.operation,
		"lineEnding":  "LF",
	}
	if s.operation == "upsert" {
		jobSpec["externalIdFieldName"] = s.externalID
	}

	body, _ := json.Marshal(jobSpec)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var res struct {
		ID string `json:"id"`
	}
	json.NewDecoder(resp.Body).Decode(&res)
	return res.ID, nil
}

func (s *SalesforceSink) uploadJobData(ctx context.Context, jobID string, msgs []hermod.Message) error {
	s.mu.RLock()
	url := fmt.Sprintf("%s/services/data/v59.0/jobs/ingest/%s/batches", s.instanceURL, jobID)
	accessToken := s.accessToken
	s.mu.RUnlock()

	// Convert messages to CSV
	if len(msgs) == 0 {
		return nil
	}

	csvBuf, err := batchCSV(msgs)
	if err != nil {
		return err
	}

	req, _ := http.NewRequestWithContext(ctx, http.MethodPut, url, csvBuf)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "text/csv")

	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

// batchCSV is the batch as the CSV a bulk job reads: a column for every field
// any record has, in name order. A field without a value is left empty, which
// Salesforce reads as "leave it as it is".
func batchCSV(msgs []hermod.Message) (*bytes.Buffer, error) {
	rows := make([]map[string]any, len(msgs))
	columns := map[string]struct{}{}
	for i, msg := range msgs {
		rows[i] = msg.Data()
		for k := range rows[i] {
			columns[k] = struct{}{}
		}
	}
	headers := slices.Sorted(maps.Keys(columns))

	buf := &bytes.Buffer{}
	w := csv.NewWriter(buf)
	_ = w.Write(headers) // a bytes.Buffer never fails; Flush's error is checked below
	record := make([]string, len(headers))
	for _, row := range rows {
		for i, h := range headers {
			record[i] = ""
			if v := row[h]; v != nil {
				record[i] = fmt.Sprintf("%v", v)
			}
		}
		_ = w.Write(record)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, fmt.Errorf("salesforce batch csv: %w", err)
	}
	return buf, nil
}

func (s *SalesforceSink) closeJob(ctx context.Context, jobID string) error {
	s.mu.RLock()
	url := fmt.Sprintf("%s/services/data/v59.0/jobs/ingest/%s", s.instanceURL, jobID)
	accessToken := s.accessToken
	s.mu.RUnlock()

	body := []byte(`{"state":"UploadComplete"}`)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPatch, url, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

func (s *SalesforceSink) Ping(ctx context.Context) error {
	if s.accessToken == "" {
		return s.authenticate(ctx)
	}
	s.mu.RLock()
	url := s.instanceURL + "/services/data/v59.0/"
	accessToken := s.accessToken
	s.mu.RUnlock()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return s.authenticate(ctx)
	}
	return nil
}

func (s *SalesforceSink) Close() error {
	return nil
}
