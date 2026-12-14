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
	"errors"
	"net"
	"net/url"
)

// SentButUnanswered reports whether err holds a client's failure to get an
// answer (a *url.Error from Do) that can have come after the request reached
// the server: anything but a failure to look up or dial the host. A send that
// failed this way may have been delivered, so it must not be repeated
// blindly. A response with an error status is an answer, not this, and so is
// any error that holds no *url.Error.
func SentButUnanswered(err error) bool {
	var ue *url.Error
	if !errors.As(err, &ue) {
		return false
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return false
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return false
	}
	return true
}
