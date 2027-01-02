// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package bedrock

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
)

// signingClient returns a copy of client that signs each request with an IAM
// access key (Signature Version 4). client itself is not changed.
func signingClient(client *http.Client, region, accessKeyID, secretAccessKey string) *http.Client {
	next := client.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	signed := *client
	signed.Transport = &signer{
		next: next, region: region, v4: v4.NewSigner(),
		creds: aws.Credentials{AccessKeyID: accessKeyID, SecretAccessKey: secretAccessKey, Source: "hermod AI connection"},
	}
	return &signed
}

type signer struct {
	next   http.RoundTripper
	region string
	creds  aws.Credentials
	v4     *v4.Signer
}

// RoundTrip implements http.RoundTripper. The request it is given is not
// modified, as the interface asks.
func (s *signer) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		var err error
		body, err = io.ReadAll(r.Body)
		_ = r.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("read request body: %w", err)
		}
	}
	out := r.Clone(r.Context())
	out.Body = io.NopCloser(bytes.NewReader(body))
	sum := sha256.Sum256(body)
	if err := s.v4.SignHTTP(out.Context(), s.creds, out, hex.EncodeToString(sum[:]), "bedrock", s.region, time.Now()); err != nil {
		return nil, fmt.Errorf("sign request: %w", err)
	}
	return s.next.RoundTrip(out)
}
