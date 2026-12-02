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
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod/cmd/hermod-agent/internal/reader"
	pb "github.com/gsoultan/hermod/pkg/agent/proto"
)

func TestZKTecoCursorSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	store := cursorStore{dir: dir, deviceID: "zkteco:192.168.10.24:4370"}
	if _, ok := store.load(); ok {
		t.Fatal("a cursor was found before any was saved")
	}
	want := reader.ZKTecoCursor{Time: "2026-12-02T08:57:13", Seen: []string{"1024|0|15"}, Count: 12431}
	if err := store.save(want); err != nil {
		t.Fatal(err)
	}
	got, ok := cursorStore{dir: dir, deviceID: "zkteco:192.168.10.24:4370"}.load()
	if !ok || got.Time != want.Time || got.Count != want.Count || len(got.Seen) != 1 {
		t.Fatalf("loaded %+v %v", got, ok)
	}
	// The file name holds no colon, which Windows refuses, and nothing of the
	// device id that could climb out of the directory.
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || strings.ContainsAny(entries[0].Name(), `:/\`) {
		t.Fatalf("files = %v", entries)
	}
	if _, ok := (cursorStore{dir: dir, deviceID: "other"}).load(); ok {
		t.Fatal("another device found this device's cursor")
	}
}

func TestZKTecoCursorUnreadableIsNone(t *testing.T) {
	dir := t.TempDir()
	store := cursorStore{dir: dir, deviceID: "z"}
	if err := os.WriteFile(filepath.Join(dir, store.name()), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.load(); ok {
		t.Fatal("a corrupt cursor was used")
	}
}

func TestValidateZKTeco(t *testing.T) {
	ok := func(z *pb.ZktecoSettings) *pb.DeviceSettings {
		return &pb.DeviceSettings{DeviceId: "zkteco:a", Kind: pb.DeviceKind_DEVICE_KIND_ZKTECO, Enabled: true, Zkteco: z}
	}
	cases := []struct {
		name string
		s    *pb.DeviceSettings
		bad  bool
	}{
		{"host and port", ok(&pb.ZktecoSettings{Address: "192.168.10.24:4370"}), false},
		{"host only takes 4370", ok(&pb.ZktecoSettings{Address: "192.168.10.24"}), false},
		{"no settings", ok(nil), true},
		{"no address", ok(&pb.ZktecoSettings{}), true},
		{"bad port", ok(&pb.ZktecoSettings{Address: "192.168.10.24:99999"}), true},
		{"check too often", ok(&pb.ZktecoSettings{Address: "h:4370", CheckIntervalS: 5}), true},
	}
	for _, c := range cases {
		if err := validate(c.s); (err != nil) != c.bad {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
}

// zkResponder answers the ZKTeco protocol just enough to be recognised: it
// accepts the session and reports a serial number, model and firmware.
func zkResponder(t *testing.T) uint16 {
	t.Helper()
	ln := listen(t)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				for {
					var top [8]byte
					if _, err := io.ReadFull(c, top[:]); err != nil {
						return
					}
					p := make([]byte, binary.LittleEndian.Uint32(top[4:]))
					if _, err := io.ReadFull(c, p); err != nil {
						return
					}
					cmd := binary.LittleEndian.Uint16(p)
					var data []byte
					switch {
					case cmd == 11 && strings.HasPrefix(string(p[8:]), "~SerialNumber"):
						data = []byte("~SerialNumber=SN9\x00")
					case cmd == 11 && strings.HasPrefix(string(p[8:]), "~DeviceName"):
						data = []byte("~DeviceName=K40\x00")
					case cmd == 1100:
						data = []byte("Ver 6.60\x00")
					}
					reply := make([]byte, 8+len(data))
					binary.LittleEndian.PutUint16(reply, 2000)
					binary.LittleEndian.PutUint16(reply[4:], 77)
					copy(reply[6:8], p[6:8])
					copy(reply[8:], data)
					out := append([]byte{0x50, 0x50, 0x82, 0x7d}, binary.LittleEndian.AppendUint32(nil, uint32(len(reply)))...)
					if _, err := c.Write(append(out, reply...)); err != nil {
						return
					}
					if cmd == 1001 {
						return
					}
				}
			}()
		}
	}()
	return uint16(ln.Addr().(*net.TCPAddr).Port)
}

// The opt-in scan also looks for ZKTeco clocks, and lists one with its model
// and serial number once it has answered the protocol.
func TestScanFindsZKTecoClocks(t *testing.T) {
	zkPort := zkResponder(t)
	quiet := listen(t) // a port 4370 that is open but not a clock
	defer quiet.Close()
	go func() {
		for {
			c, err := quiet.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	srv := &server{}
	opt := options(t.TempDir(), serve(t, srv))
	opt.ScanSubnets = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	opt.ScanPort = 1 // nothing listens there
	opt.ZKTecoScanPorts = []uint16{zkPort, uint16(quiet.Addr().(*net.TCPAddr).Port)}
	opt.DiscoverInterval = 50 * time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, opt) }()
	t.Cleanup(func() { cancel(); <-done })

	id := fmt.Sprintf("zkteco:127.0.0.1:%d", zkPort)
	eventually(t, "the clock in the device list", func() bool {
		_, devs := srv.snapshot()
		for _, d := range devs {
			if d.GetDeviceId() == id && d.GetKind() == pb.DeviceKind_DEVICE_KIND_ZKTECO && d.GetDiscoveredBy() == "scan" &&
				d.GetProduct() == "K40" && d.GetSerialNumber() == "SN9" && d.GetZkteco().GetFirmware() == "Ver 6.60" {
				return true
			}
		}
		return false
	})
	_, devs := srv.snapshot()
	for _, d := range devs {
		if d.GetKind() == pb.DeviceKind_DEVICE_KIND_ZKTECO && d.GetDeviceId() != id {
			t.Errorf("listed %s, which is not a clock", d.GetDeviceId())
		}
	}
}
