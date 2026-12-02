// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package storage

import (
	"strings"
	"testing"
)

func zkDevice(z *AgentZKTeco) AgentDevice {
	return AgentDevice{DeviceID: "zkteco:192.168.10.24:4370", Kind: AgentDeviceZKTeco, Name: "Lobby", Enabled: true, ZKTeco: z}
}

func TestValidateAgentDevicesZKTeco(t *testing.T) {
	cases := []struct {
		name string
		z    *AgentZKTeco
		want string // "" accepts; otherwise part of the error
	}{
		{"defaults", &AgentZKTeco{Address: "192.168.10.24"}, ""},
		{"everything", &AgentZKTeco{Address: "192.168.10.24:4370", UDP: true, CommKey: "123456", TimeZone: "Asia/Jakarta",
			Live: true, CheckIntervalS: 60, ReadUsers: true, FromStart: true, TimeoutMS: 5000}, ""},
		{"no settings", nil, "address"},
		{"no address", &AgentZKTeco{}, "address"},
		{"comm key not a number", &AgentZKTeco{Address: "h", CommKey: "abc"}, "comm key"},
		{"comm key too long", &AgentZKTeco{Address: "h", CommKey: "1234567"}, "comm key"},
		{"unknown zone", &AgentZKTeco{Address: "h", TimeZone: "Mars/Olympus"}, "time zone"},
		{"check too often", &AgentZKTeco{Address: "h", CheckIntervalS: 5}, "check"},
		{"timeout too long", &AgentZKTeco{Address: "h", TimeoutMS: 120000}, "timeout"},
	}
	for _, c := range cases {
		err := ValidateAgentDevices([]AgentDevice{zkDevice(c.z)})
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: refused: %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(strings.ToLower(err.Error()), c.want)):
			t.Errorf("%s: err = %v, want one about %q", c.name, err, c.want)
		}
	}
	// Settings of another kind on a ZKTeco device are refused, as for the
	// other kinds.
	d := zkDevice(&AgentZKTeco{Address: "h"})
	d.TCP = &AgentTCP{Address: "h:1", Mode: "client"}
	if err := ValidateAgentDevices([]AgentDevice{d}); err == nil {
		t.Error("a ZKTeco device with TCP settings was accepted")
	}
}

func TestSealAgentDevicesEncryptsTheCommKey(t *testing.T) {
	plain := []AgentDevice{zkDevice(&AgentZKTeco{Address: "h", CommKey: "123456"}), serialDevice("usb:1")}
	sealed := SealAgentDevices(plain)
	if got := sealed[0].ZKTeco.CommKey; got == "123456" || !strings.HasPrefix(got, "enc:") {
		t.Fatalf("sealed comm key = %q", got)
	}
	if plain[0].ZKTeco.CommKey != "123456" {
		t.Fatal("sealing changed the caller's devices")
	}
	opened := OpenAgentDevices(sealed)
	if opened[0].ZKTeco.CommKey != "123456" {
		t.Fatalf("opened comm key = %q", opened[0].ZKTeco.CommKey)
	}
}

func TestRedactAgentDevicesHidesTheCommKey(t *testing.T) {
	out := RedactAgentDevices([]AgentDevice{zkDevice(&AgentZKTeco{Address: "h", CommKey: "123456"}),
		zkDevice(&AgentZKTeco{Address: "h"})})
	if out[0].ZKTeco.CommKey != "" || !out[0].ZKTeco.CommKeySet {
		t.Fatalf("redacted = %+v", out[0].ZKTeco)
	}
	if out[1].ZKTeco.CommKeySet {
		t.Fatal("a device without a comm key says it has one")
	}
}

func TestKeepAgentSecretsKeepsAnUnchangedCommKey(t *testing.T) {
	old := []AgentDevice{zkDevice(&AgentZKTeco{Address: "h", CommKey: "123456"})}
	// The form sends the device back without the key it never saw.
	kept := KeepAgentSecrets([]AgentDevice{zkDevice(&AgentZKTeco{Address: "h2", CommKeySet: true})}, old)
	if kept[0].ZKTeco.CommKey != "123456" || kept[0].ZKTeco.Address != "h2" || kept[0].ZKTeco.CommKeySet {
		t.Fatalf("kept = %+v", kept[0].ZKTeco)
	}
	// "0" is how a user says the device has no key any more.
	cleared := KeepAgentSecrets([]AgentDevice{zkDevice(&AgentZKTeco{Address: "h", CommKey: "0"})}, old)
	if cleared[0].ZKTeco.CommKey != "" {
		t.Fatalf("cleared = %q", cleared[0].ZKTeco.CommKey)
	}
	changed := KeepAgentSecrets([]AgentDevice{zkDevice(&AgentZKTeco{Address: "h", CommKey: "777"})}, old)
	if changed[0].ZKTeco.CommKey != "777" {
		t.Fatalf("changed = %q", changed[0].ZKTeco.CommKey)
	}
}
