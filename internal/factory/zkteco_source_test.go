// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".


package factory

import (
	"testing"

	"github.com/gsoultan/hermod"
)

func TestZKTecoADMSSourceIsBuiltFromItsConfig(t *testing.T) {
	src, err := CreateSource(SourceConfig{ID: "z1", Type: "zkteco_adms", Config: hermod.StringMap{
		"serials": "CN8R2134500127, CN8R2134500128", "time_zone": "Asia/Jakarta", "names": "true", "allow_from": "10.0.0.0/24"}})
	if err != nil {
		t.Fatalf("CreateSource: %v", err)
	}
	_ = src.Close()
	if _, err := CreateSource(SourceConfig{ID: "z2", Type: "zkteco_adms", Config: hermod.StringMap{}}); err == nil {
		t.Fatal("an ADMS source with no clock was built")
	}
}
