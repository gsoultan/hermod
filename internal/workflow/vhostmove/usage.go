// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package vhostmove

import (
	"cmp"
	"context"
	"slices"
)

// Count is how many workflows use one connection.
type Count struct {
	Total int `json:"total"`
	// OtherVHosts is how many of them are outside the connection's own vhost.
	OtherVHosts int `json:"other_vhosts"`
}

// Foreign is a connection in another vhost that a flow of the vhost asked
// about uses. Name and Type are left out when the caller cannot use that
// vhost.
type Foreign struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Type     string `json:"type,omitempty"`
	VHost    string `json:"vhost"`
	UsedHere int    `json:"used_here"`
}

// Usage is what the Connections page needs to say who uses what.
type Usage struct {
	Sources map[string]Count `json:"sources"`
	Sinks   map[string]Count `json:"sinks"`
	Foreign []Foreign        `json:"foreign"`
}

// ConnectionUsage counts, for every connection in a vhost visible reports
// true for, the workflows in any vhost that use it, directly or through a
// connection that links to it. For a single vhost (not "", "all") it also
// lists the connections of other vhosts that vhost's workflows use.
func ConnectionUsage(ctx context.Context, store Reader, vhost string, visible func(vhost string) bool) (Usage, error) {
	u := Usage{Sources: map[string]Count{}, Sinks: map[string]Count{}, Foreign: []Foreign{}}
	idx, err := Planner{Store: store}.load(ctx)
	if err != nil {
		return u, err
	}
	single := vhost != "" && vhost != "all"
	if single {
		vhost = NormalizeVHost(vhost)
	}
	here := map[key]int{}
	for _, wf := range idx.workflows {
		wfVHost := NormalizeVHost(wf.VHost)
		direct, _ := refs(wf)
		for _, k := range idx.closure(direct) {
			own := idx.vhostOf(k)
			if single && wfVHost == vhost && own != vhost {
				here[k]++
			}
			if visible(own) {
				u.count(k, wfVHost != own)
			}
		}
	}
	for k, n := range here {
		u.Foreign = append(u.Foreign, idx.foreign(k, n, visible))
	}
	slices.SortFunc(u.Foreign, func(a, b Foreign) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.VHost, b.VHost), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return u, nil
}

// count adds one workflow to k's row, noting whether it runs in another vhost.
func (u Usage) count(k key, elsewhere bool) {
	counts := u.Sinks
	if k.kind == KindSource {
		counts = u.Sources
	}
	c := counts[k.id]
	c.Total++
	if elsewhere {
		c.OtherVHosts++
	}
	counts[k.id] = c
}

// foreign describes a connection of another vhost used n times here. Its name
// and type are left out when the caller may not see that vhost.
func (idx *index) foreign(k key, n int, visible func(vhost string) bool) Foreign {
	f := Foreign{Kind: k.kind, ID: k.id, VHost: idx.vhostOf(k), UsedHere: n}
	switch {
	case !visible(f.VHost):
	case k.kind == KindSource:
		f.Name, f.Type = idx.sources[k.id].Name, idx.sources[k.id].Type
	default:
		f.Name, f.Type = idx.sinks[k.id].Name, idx.sinks[k.id].Type
	}
	return f
}
