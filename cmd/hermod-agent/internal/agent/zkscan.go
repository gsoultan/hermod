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
	"errors"

	"net/netip"
	"sync"

	"github.com/gsoultan/hermod/cmd/hermod-agent/internal/discover"
	"github.com/gsoultan/hermod/cmd/hermod-agent/internal/reader"
	"github.com/gsoultan/hermod/cmd/hermod-agent/internal/zkteco"
	pb "github.com/gsoultan/hermod/pkg/agent/proto"
)

// scanZKTeco finds open ZKTeco ports on the scanned subnets and asks each
// whether it is a clock. One that answers the protocol is listed with its
// model and serial number; one that wants a Comm key is listed without them.
func (d *discovery) scanZKTeco(ctx context.Context) []*pb.Device {
	var open []netip.AddrPort
	for _, port := range d.opt.ZKTecoScanPorts {
		hits, err := discover.Scan(ctx, d.opt.ScanSubnets, port, scanTimeout)
		if err != nil && ctx.Err() == nil {
			d.opt.Log.Warn("ZKTeco scan failed", "port", port, "err", err)
		}
		open = append(open, hits...)
	}
	var (
		mu    sync.Mutex
		found []*pb.Device
		wg    sync.WaitGroup
		slots = make(chan struct{}, zktecoProbes)
	)
	for _, ap := range open {
		if d.claimed != nil && d.claimed(ap.String()) {
			continue
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			if dev, ok := probeZKTeco(ctx, ap.String()); ok {
				mu.Lock()
				found = append(found, dev)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return found
}

// probeZKTeco opens a session with addr and reads who it is. It changes
// nothing on the device.
func probeZKTeco(ctx context.Context, addr string) (*pb.Device, bool) {
	ctx, cancel := context.WithTimeout(ctx, zktecoProbeTimeout)
	defer cancel()
	dev := &pb.Device{DeviceId: "zkteco:" + addr, Kind: pb.DeviceKind_DEVICE_KIND_ZKTECO, Port: addr,
		StableId: true, Present: true, DiscoveredBy: "scan"}
	c, err := zkteco.Dial(ctx, addr, zkteco.Options{Timeout: zktecoProbeTimeout})
	if errors.Is(err, zkteco.ErrCommKey) {
		dev.Zkteco = &pb.ZktecoStatus{Error: "the clock needs its Comm key"}
		return dev, true
	}
	if err != nil {
		return nil, false
	}
	defer func() { _ = c.Close() }()
	info, err := c.Info(ctx)
	if err != nil || info.SerialNumber == "" {
		return nil, false
	}
	dev.Product, dev.SerialNumber = info.Model, info.SerialNumber
	dev.Zkteco = &pb.ZktecoStatus{SerialNumber: info.SerialNumber, Model: info.Model,
		Firmware: info.Firmware, Platform: info.Platform}
	return dev, true
}

// claims reports whether a running reader uses addr, so discovery leaves
// that device alone.
func (r *readers) claims(addr string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, run := range r.running {
		if s := run.settings; s.GetKind() == pb.DeviceKind_DEVICE_KIND_ZKTECO {
			if reader.ZKTecoAddress(s.GetZkteco().GetAddress()) == addr {
				return true
			}
		}
	}
	return false
}
