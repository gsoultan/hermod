// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package connections

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gsoultan/hermod/pkg/llm/connect"
)

// Policy is a vhost's data residency rule.
type Policy struct {
	// Restricted turns the rule on. Off, data may go to any provider.
	Restricted bool `json:"restricted"`
	// Regions are where a provider may be besides the vhost's own servers,
	// which are always allowed: a region (eu-central-1) or every region
	// starting with a name (eu-*). None means self-hosted only.
	Regions []string `json:"regions,omitempty"`
}

// Validate reports what is wrong with the rule before it is saved.
func (p Policy) Validate() error {
	if len(p.Regions) > maxRegions {
		return fmt.Errorf("a data residency rule may list at most %d regions", maxRegions)
	}
	for _, r := range p.Regions {
		if r == SelfHosted || !placePattern.MatchString(r) {
			return fmt.Errorf("%q is not a region: use one such as eu-central-1, or a group such as eu-*", r)
		}
	}
	return nil
}

// Allows reports whether data may go to place, as Locate names it. A place
// that is a group of regions needs an entry covering the whole group, and an
// unknown place is refused.
func (p Policy) Allows(place string) bool {
	if !p.Restricted || place == SelfHosted {
		return true
	}
	if place == "" {
		return false
	}
	return slices.ContainsFunc(p.Regions, func(r string) bool {
		prefix, group := strings.CutSuffix(r, "*")
		return r == place || group && strings.HasPrefix(place+"-", prefix)
	})
}

// Describe says where the rule lets data go.
func (p Policy) Describe() string {
	switch {
	case !p.Restricted:
		return "any provider"
	case len(p.Regions) == 0:
		return "self-hosted AI servers only"
	}
	return "self-hosted AI servers and the regions " + strings.Join(p.Regions, ", ")
}

// ResidencyError is the refusal of a provider the vhost's rule does not allow.
type ResidencyError struct {
	Provider string
	// Place is where the provider handles data; empty when Hermod cannot tell.
	Place  string
	Policy Policy
}

func (e *ResidencyError) Error() string {
	where := "could handle the data anywhere"
	if e.Place != "" {
		where = "handles the data in " + e.Place
	}
	return fmt.Sprintf("the vhost's data residency rule allows %s, and %s %s", e.Policy.Describe(), e.Provider, where)
}

// Check refuses a connection the rule does not allow, with a *ResidencyError.
// s must be complete: its model is part of where a call runs.
func (p Policy) Check(s connect.Spec, declared string) error {
	if !p.Restricted {
		return nil
	}
	place := Locate(s, declared)
	if p.Allows(place) {
		return nil
	}
	return &ResidencyError{Provider: connect.Normalise(s.Kind), Place: place, Policy: p}
}
