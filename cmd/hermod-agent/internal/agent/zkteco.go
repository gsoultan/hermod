// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/gsoultan/hermod/cmd/hermod-agent/internal/reader"
	"github.com/gsoultan/hermod/cmd/hermod-agent/internal/spool"
	pb "github.com/gsoultan/hermod/pkg/agent/proto"
)

// minZKTecoCheck is the shortest log check interval the agent accepts.
const minZKTecoCheck = 10

// cursorStore keeps one ZKTeco clock's cursor in the agent's data folder.
type cursorStore struct {
	dir      string
	deviceID string
}

// name is a file name for the device id that any file system accepts.
func (c cursorStore) name() string {
	sum := sha256.Sum256([]byte(c.deviceID))
	return "cursor-" + hex.EncodeToString(sum[:12]) + ".json"
}

func (c cursorStore) load() (reader.ZKTecoCursor, bool) {
	b, err := os.ReadFile(filepath.Join(c.dir, c.name()))
	if err != nil {
		return reader.ZKTecoCursor{}, false
	}
	var cur reader.ZKTecoCursor
	if json.Unmarshal(b, &cur) != nil {
		return reader.ZKTecoCursor{}, false
	}
	return cur, true
}

// save writes the cursor to a temporary file and renames it over the old
// one, so a crash leaves either cursor whole.
func (c cursorStore) save(cur reader.ZKTecoCursor) error {
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(cur)
	if err != nil {
		return err
	}
	path := filepath.Join(c.dir, c.name())
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func validateZKTeco(s *pb.DeviceSettings) error {
	z := s.GetZkteco()
	if z == nil {
		return errors.New("ZKTeco device needs its ZKTeco settings")
	}
	addr := reader.ZKTecoAddress(z.GetAddress())
	if err := validateHostPort(addr); err != nil {
		return err
	}
	_, port, _ := net.SplitHostPort(addr)
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("address %q: port must be 1 to 65535", z.GetAddress())
	}
	if c := z.GetCheckIntervalS(); c != 0 && c < minZKTecoCheck {
		return fmt.Errorf("check interval %d s: at least %d", c, minZKTecoCheck)
	}
	return nil
}

// runZKTeco reads a ZKTeco clock. Its punches go to the spool directly,
// not through the batcher, so the cursor moves only once they are written.
func (r *readers) runZKTeco(ctx context.Context, s *pb.DeviceSettings, run *running) {
	id := s.GetDeviceId()
	addr := reader.ZKTecoAddress(s.GetZkteco().GetAddress())
	store := cursorStore{dir: r.stateDir, deviceID: id}
	reader.RunZKTeco(ctx, reader.ZKTecoConfig{
		Settings: s.GetZkteco(),
		Write: func(recs [][]byte) error {
			return r.write(id, addr, recs, time.Now())
		},
		LoadCursor: store.load,
		SaveCursor: store.save,
		OnStatus: func(st reader.Status, err error) {
			if run.status.Swap(int32(st)) != int32(st) {
				r.log.Info("device "+st.String(), "device", id, "name", s.GetName(), "err", err)
			}
			r.notify()
		},
		OnDevice: func(st *pb.ZktecoStatus) {
			run.zkteco.Store(st)
			r.notify()
		},
	})
}

// spoolWriter writes records straight to the spool.
func spoolWriter(sp *spool.Spool) func(deviceID, port string, raws [][]byte, at time.Time) error {
	return func(deviceID, port string, raws [][]byte, at time.Time) error {
		recs := make([]spool.Record, len(raws))
		for i, raw := range raws {
			recs[i] = spool.Record{DeviceID: deviceID, Port: port, ReceivedAt: at.UnixNano(), Raw: raw}
		}
		_, err := sp.Append(recs)
		return err
	}
}
