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
	"context"
	"net"
	"strings"
	"time"
)

// emailLookupTimeout bounds the DNS lookup one submission may wait on.
const emailLookupTimeout = 3 * time.Second

// domainAcceptsMail reports whether a domain has a mail server: an MX record,
// or failing that an address, which RFC 5321 treats as an implicit MX. A
// variable so tests need no network.
var domainAcceptsMail = func(ctx context.Context, domain string) bool {
	ctx, cancel := context.WithTimeout(ctx, emailLookupTimeout)
	defer cancel()
	if mx, err := net.DefaultResolver.LookupMX(ctx, domain); err == nil && len(mx) > 0 {
		return !(len(mx) == 1 && mx[0].Host == ".") // RFC 7505 null MX: takes no mail
	}
	addrs, err := net.DefaultResolver.LookupHost(ctx, domain)
	return err == nil && len(addrs) > 0
}

// checkEmailDomains refuses an address whose domain takes no mail, for the
// email fields set to Strict Email Verification. It runs after the cheap checks
// so a malformed address never reaches DNS.
func checkEmailDomains(ctx context.Context, fields []FormField, answers map[string]any) error {
	for _, f := range fields {
		if !strings.EqualFold(f.Type, "email") || !f.VerifyEmail {
			continue
		}
		addr, _ := answers[f.Name].(string)
		at := strings.LastIndexByte(addr, '@')
		if at < 0 {
			continue
		}
		if !domainAcceptsMail(ctx, strings.ToLower(addr[at+1:])) {
			return answerErr(f, "this email address's domain does not receive mail")
		}
	}
	return nil
}
