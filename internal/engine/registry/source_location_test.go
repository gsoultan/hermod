// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package registry

import (
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
)

// The change capture watch locates a source to check it. MongoDB has no
// database/sql driver, so it used to be refused as unsupported.
func TestSourceLocationOfMongoDB(t *testing.T) {
	r := NewRegistry(nil)
	t.Cleanup(r.Close)
	for _, tc := range []struct {
		cfg  map[string]string
		want string
	}{
		{map[string]string{"uri": "mongodb://u:p@m1,m2/shop?replicaSet=rs0"}, "mongodb://u:p@m1,m2/shop?replicaSet=rs0"},
		{map[string]string{"host": "m1", "port": "27017", "user": "u", "password": "p"}, "mongodb://u:p@m1:27017"},
		{map[string]string{"host": "m1", "port": "27017"}, "mongodb://m1:27017"},
	} {
		conn, driver, err := r.SourceLocation(t.Context(), storage.Source{Type: "mongodb", Config: tc.cfg})
		if err != nil || driver != "mongodb" || conn != tc.want {
			t.Errorf("SourceLocation(%v) = %q, %q, %v; want %q", tc.cfg, conn, driver, err, tc.want)
		}
	}
}
