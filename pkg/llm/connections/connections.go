// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package connections holds a vhost's saved AI connections and its data
// residency rule: which AI servers the vhost's data may be sent to.
//
// A connection names a provider once -- its address, region, model and the
// vhost secret that holds its key -- so that AI steps refer to it by name
// instead of each carrying a copy. It is named rather than numbered so that a
// workflow moved, imported or promoted to another vhost finds that vhost's
// own connection of the same name.
package connections

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gsoultan/hermod/pkg/llm/connect"
)

// Settings is what one vhost has set up for AI.
type Settings struct {
	Residency   Policy       `json:"residency"`
	Connections []Connection `json:"connections"`
}

// Connection is one saved AI connection.
type Connection struct {
	Name string `json:"name"`
	// Provider is a connect.Spec Kind.
	Provider string `json:"provider"`
	// Model is used by a step that names none of its own.
	Model   string `json:"model,omitempty"`
	BaseURL string `json:"base_url,omitempty"`
	// APIKey is a reference to a secret, {{secret.NAME}}, never a key. For
	// bedrock the secret holds a Bedrock API key or, with AccessKeyID, that
	// access key's secret; for vertex, a service account's JSON key.
	APIKey string `json:"api_key,omitempty"`
	// AccessKeyID is bedrock's AWS access key id.
	AccessKeyID string `json:"access_key_id,omitempty"`
	// Region is bedrock's AWS region or vertex's location.
	Region string `json:"region,omitempty"`
	// Project is vertex's Google Cloud project.
	Project    string `json:"project,omitempty"`
	AuthHeader string `json:"auth_header,omitempty"`
	JSONMode   string `json:"json_mode,omitempty"`
	// MaxConcurrency caps the calls in flight on this connection in one
	// Hermod process, whichever steps make them (0 = no cap).
	MaxConcurrency int `json:"max_concurrency,omitempty"`
	// DeclaredLocation is where an administrator says this provider handles
	// data, for one whose location Hermod cannot tell from its address: a
	// region, a group of them (eu-*), or SelfHosted.
	DeclaredLocation string `json:"declared_location,omitempty"`

	UpdatedBy string    `json:"updated_by,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitzero"`
}

// Spec is the connection as connect.Build takes it, with the key and the
// access key id still the references they were saved as.
func (c Connection) Spec() connect.Spec {
	return connect.Spec{
		Kind: c.Provider, BaseURL: c.BaseURL, APIKey: c.APIKey, Region: c.Region, Project: c.Project,
		AccessKeyID: c.AccessKeyID, AuthHeader: c.AuthHeader, JSONMode: c.JSONMode, Model: c.Model,
		MaxConcurrency: c.MaxConcurrency,
	}
}

// Bounds on one vhost's settings, which are read on every AI step's call.
const (
	MaxConnections = 100
	maxRegions     = 64
	maxField       = 512
	maxConcurrency = 1000
)

var (
	namePattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.-]{0,63}$`)
	secretPattern = regexp.MustCompile(`^\{\{\s*secret(?:\.[A-Za-z_][A-Za-z0-9_]*|\(\s*(?:"[A-Za-z_][A-Za-z0-9_]*"|'[A-Za-z_][A-Za-z0-9_]*')\s*\))\s*\}\}$`)
	// placePattern is a region, or a group of regions ending in -*.
	placePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*(-\*)?$`)
	tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]*$`)
)

// keyless are the kinds that run without a key.
var keyless = []string{"ollama", "openai_compatible"}

// Find returns the connection with this name.
func (s Settings) Find(name string) (Connection, bool) {
	for _, c := range s.Connections {
		if c.Name == name {
			return c, true
		}
	}
	return Connection{}, false
}

// DeclaredAt is the location an administrator declared on a connection to the
// same server as baseURL, or "".
func (s Settings) DeclaredAt(baseURL string) string {
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" {
		return ""
	}
	for _, c := range s.Connections {
		if c.DeclaredLocation == "" || c.BaseURL == "" {
			continue
		}
		if other, err := url.Parse(c.BaseURL); err == nil && strings.EqualFold(other.Host, u.Host) {
			return c.DeclaredLocation
		}
	}
	return ""
}

// Validate reports what is wrong with the settings before they are saved. No
// error repeats a key somebody typed where a reference belongs.
func (s Settings) Validate() error {
	if err := s.Residency.Validate(); err != nil {
		return err
	}
	if len(s.Connections) > MaxConnections {
		return fmt.Errorf("a vhost may hold at most %d AI connections", MaxConnections)
	}
	seen := make(map[string]bool, len(s.Connections))
	for _, c := range s.Connections {
		if err := c.Validate(); err != nil {
			return err
		}
		if seen[c.Name] {
			return fmt.Errorf("there are two AI connections named %q", c.Name)
		}
		seen[c.Name] = true
	}
	return nil
}

// Validate reports what is wrong with one connection.
func (c Connection) Validate() error {
	if !ValidName(c.Name) {
		return errors.New("an AI connection needs a name of at most 64 letters, digits, spaces, dots, dashes or underscores, starting with a letter or digit")
	}
	wrong := func(format string, args ...any) error {
		return fmt.Errorf("AI connection %q: %s", c.Name, fmt.Sprintf(format, args...))
	}
	kind := connect.Normalise(c.Provider)
	if !slices.Contains(connect.Kinds(), kind) {
		return wrong("choose a provider (one of %s)", strings.Join(connect.Kinds(), ", "))
	}
	for name, v := range map[string]string{
		"model": c.Model, "base_url": c.BaseURL, "api_key": c.APIKey, "access_key_id": c.AccessKeyID,
		"region": c.Region, "project": c.Project,
	} {
		if len(v) > maxField {
			return wrong("%s is longer than %d characters", name, maxField)
		}
	}
	if err := c.validateKey(kind, wrong); err != nil {
		return err
	}
	if err := c.validateAddress(kind, wrong); err != nil {
		return err
	}
	if c.MaxConcurrency < 0 || c.MaxConcurrency > maxConcurrency {
		return wrong("the limit on calls at once must be between 0 (none) and %d", maxConcurrency)
	}
	if !tokenPattern.MatchString(c.AuthHeader) {
		return wrong("the auth header must be a header name")
	}
	if c.DeclaredLocation != "" && !ValidPlace(c.DeclaredLocation) {
		return wrong("the data location must be %q, a region such as eu-central-1, or a group such as eu-*", SelfHosted)
	}
	return nil
}

func (c Connection) validateKey(kind string, wrong func(string, ...any) error) error {
	if c.APIKey == "" {
		if slices.Contains(keyless, kind) {
			return nil
		}
		return wrong("choose the secret that holds its key")
	}
	if !secretPattern.MatchString(c.APIKey) {
		return wrong("the key must be a reference to a secret, such as {{secret.OPENAI_API_KEY}}, not the key itself")
	}
	if !tokenPattern.MatchString(c.AccessKeyID) && !secretPattern.MatchString(c.AccessKeyID) {
		return wrong("the access key id must be the id itself or a reference to a secret")
	}
	return nil
}

func (c Connection) validateAddress(kind string, wrong func(string, ...any) error) error {
	switch kind {
	case "bedrock", "vertex":
		if c.Region == "" {
			return wrong("choose its region")
		}
		if !placePattern.MatchString(c.Region) || strings.HasSuffix(c.Region, "*") {
			return wrong("%q is not a region", c.Region)
		}
	case "openai_compatible", "mimir":
		if c.BaseURL == "" {
			return wrong("enter the server's address")
		}
	}
	if c.BaseURL == "" {
		return nil
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || strings.Contains(c.BaseURL, "{{") || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return wrong("the address must be an http or https URL")
	}
	if u.User != nil {
		return wrong("the address must not hold a user name or password")
	}
	return nil
}

// ValidName reports whether name may name a connection.
func ValidName(name string) bool {
	return namePattern.MatchString(name) && strings.TrimSpace(name) == name
}
