// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package http

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gsoultan/hermod/internal/config"
)

// formTokenMaxAge is how long a loaded form may wait before it is sent.
const formTokenMaxAge = 24 * time.Hour

var errNoFormToken = errors.New("this form must be sent from its page; reload it and try again")

// processKey signs tokens when Hermod has no session secret yet. Tokens it
// signs stop verifying on a restart, which a reload of the form recovers.
var processKey = sync.OnceValue(func() []byte {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return b
})

// formTokenKey is derived from the session secret, so every replica sharing
// the database accepts a token another one issued.
func formTokenKey() []byte {
	if cfg, err := config.LoadDBConfig(); err == nil && strings.TrimSpace(cfg.JWTSecret) != "" {
		sum := sha256.Sum256([]byte("hermod-form-token\x00" + cfg.JWTSecret))
		return sum[:]
	}
	return processKey()
}

func tokenMAC(key []byte, sourceID, issued, nonce string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(sourceID + "\x00" + issued + "\x00" + nonce))
	return hex.EncodeToString(m.Sum(nil))
}

// issueFormToken is the hidden value a form page carries: when it was served
// and for which form, signed. It replaces two cookies, which a browser
// withholds from a form embedded on another site and which a bot that never
// loaded the page simply did not send, skipping the check.
func issueFormToken(sourceID string, now time.Time) string {
	issued := strconv.FormatInt(now.UnixMilli(), 10)
	nb := make([]byte, 8)
	_, _ = rand.Read(nb)
	nonce := hex.EncodeToString(nb)
	return issued + "." + nonce + "." + tokenMAC(formTokenKey(), sourceID, issued, nonce)
}

// checkFormToken refuses a token that this server did not sign for this form,
// that is older than a day, or that came back sooner than a person could fill
// the form in.
func checkFormToken(token, sourceID string, minWait time.Duration, now time.Time) error {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return errNoFormToken
	}
	want := tokenMAC(formTokenKey(), sourceID, parts[0], parts[1])
	if !hmac.Equal([]byte(want), []byte(parts[2])) {
		return errNoFormToken
	}
	ms, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return errNoFormToken
	}
	age := now.Sub(time.UnixMilli(ms))
	if age > formTokenMaxAge || age < -time.Minute {
		return errors.New("this form has expired; reload it and try again")
	}
	if age < minWait {
		return errors.New("submitted too quickly")
	}
	return nil
}
