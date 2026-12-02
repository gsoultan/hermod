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
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/gsoultan/hermod/internal/storage/configsecrets"
)

// AgentZKTeco reads a ZKTeco time attendance clock over its standalone
// protocol. The agent only reads: punches, and the user list when ReadUsers
// is set; never biometric templates or passwords.
type AgentZKTeco struct {
	// Address is host or host:port; port 4370 when none is given.
	Address string `json:"address"`
	// UDP is for older ZEM100 and ZEM200 firmware; TCP otherwise.
	UDP bool `json:"udp,omitempty"`
	// CommKey is the clock's Comm password, up to six digits. It is
	// encrypted at rest and never returned by the API: responses carry
	// CommKeySet instead, and an update that leaves it empty keeps it.
	// "0" clears it.
	CommKey    string `json:"comm_key,omitempty"`
	CommKeySet bool   `json:"comm_key_set,omitempty"`
	// TimeZone is the IANA zone the clock's wall-clock times are in. Empty
	// means UTC.
	TimeZone string `json:"time_zone,omitempty"`
	// Live asks the clock to send each punch as it happens.
	Live bool `json:"live,omitempty"`
	// CheckIntervalS is how often the whole log is read; 0 means 60, at
	// least 10.
	CheckIntervalS int `json:"check_interval_s,omitempty"`
	// ReadUsers reads the user list so punches carry names.
	ReadUsers bool `json:"read_users,omitempty"`
	// FromStart sends the punches already on the clock when it is first
	// read; otherwise only later ones.
	FromStart bool `json:"from_start,omitempty"`
	TimeoutMS int  `json:"timeout_ms,omitempty"`
}

// AgentZKTecoStatus is a ZKTeco clock as it last answered the agent. Clock
// and LastPunch are the clock's wall time, "2006-01-02T15:04:05", in the
// device's time zone; ClockReadAt is when the agent read Clock.
type AgentZKTecoStatus struct {
	SerialNumber  string    `json:"serial_number,omitempty"`
	Model         string    `json:"model,omitempty"`
	Firmware      string    `json:"firmware,omitempty"`
	Platform      string    `json:"platform,omitempty"`
	Users         int       `json:"users"`
	Punches       int       `json:"punches"`
	PunchCapacity int       `json:"punch_capacity"`
	Clock         string    `json:"clock,omitempty"`
	ClockReadAt   time.Time `json:"clock_read_at,omitzero"`
	LastPunch     string    `json:"last_punch,omitempty"`
	Error         string    `json:"error,omitempty"`
}

// Bounds on a ZKTeco device's settings, matching what the agent accepts.
const (
	minZKTecoCheckS    = 10
	maxZKTecoTimeoutMS = 60000
	maxZKTecoCommKey   = 999999
)

func validateAgentZKTeco(z *AgentZKTeco) error {
	if z == nil || z.Address == "" {
		return errors.New("a ZKTeco device needs the clock's address")
	}
	addr := z.Address
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, "4370")
	}
	if err := hostAndPort(addr); err != nil {
		return err
	}
	if z.CommKey != "" {
		if n, err := strconv.Atoi(z.CommKey); err != nil || n < 0 || n > maxZKTecoCommKey {
			return fmt.Errorf("the Comm key is a number from 0 to %d", maxZKTecoCommKey)
		}
	}
	if z.TimeZone != "" {
		if _, err := time.LoadLocation(z.TimeZone); err != nil {
			return fmt.Errorf("unknown time zone %q", z.TimeZone)
		}
	}
	if z.CheckIntervalS != 0 && z.CheckIntervalS < minZKTecoCheckS {
		return fmt.Errorf("check the log at most every %d seconds", minZKTecoCheckS)
	}
	if z.TimeoutMS < 0 || z.TimeoutMS > maxZKTecoTimeoutMS {
		return fmt.Errorf("the timeout is 0 to %d ms", maxZKTecoTimeoutMS)
	}
	return nil
}

// eachZKTeco returns a copy of devices with f applied to a copy of each
// ZKTeco device's settings.
func eachZKTeco(devices []AgentDevice, f func(i int, z *AgentZKTeco)) []AgentDevice {
	out := make([]AgentDevice, len(devices))
	copy(out, devices)
	for i := range out {
		if out[i].ZKTeco != nil {
			z := *out[i].ZKTeco
			f(i, &z)
			out[i].ZKTeco = &z
		}
	}
	return out
}

// SealAgentDevices encrypts the secrets in devices for storage.
func SealAgentDevices(devices []AgentDevice) []AgentDevice {
	return eachZKTeco(devices, func(_ int, z *AgentZKTeco) {
		z.CommKeySet = false
		if z.CommKey != "" && !configsecrets.IsEncrypted(z.CommKey) {
			z.CommKey = configsecrets.Encrypt(map[string]string{"comm_key": z.CommKey})["comm_key"]
		}
	})
}

// OpenAgentDevices decrypts the secrets SealAgentDevices encrypted.
func OpenAgentDevices(devices []AgentDevice) []AgentDevice {
	return eachZKTeco(devices, func(_ int, z *AgentZKTeco) {
		z.CommKey = configsecrets.Decrypt(map[string]string{"comm_key": z.CommKey})["comm_key"]
	})
}

// RedactAgentDevices removes secrets from devices for an API response,
// saying only whether each was set.
func RedactAgentDevices(devices []AgentDevice) []AgentDevice {
	return eachZKTeco(devices, func(_ int, z *AgentZKTeco) {
		z.CommKeySet = z.CommKey != ""
		z.CommKey = ""
	})
}

// KeepAgentSecrets fills in the secrets an update left empty from the
// device's saved settings, since the API never showed them; "0" clears a
// Comm key.
func KeepAgentSecrets(devices, saved []AgentDevice) []AgentDevice {
	old := make(map[string]string, len(saved))
	for _, d := range saved {
		if d.ZKTeco != nil {
			old[d.DeviceID] = d.ZKTeco.CommKey
		}
	}
	return eachZKTeco(devices, func(i int, z *AgentZKTeco) {
		z.CommKeySet = false
		switch z.CommKey {
		case "":
			z.CommKey = old[devices[i].DeviceID]
		case "0":
			z.CommKey = ""
		}
	})
}
