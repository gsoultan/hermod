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
	"strings"
	"testing"

	"github.com/gsoultan/hermod/pkg/llm/connect"
)

func TestLocate(t *testing.T) {
	spec := func(kind, base, region, model string) connect.Spec {
		return connect.Spec{Kind: kind, BaseURL: base, Region: region, Model: model}
	}
	cases := []struct {
		name     string
		spec     connect.Spec
		declared string
		want     string
	}{
		{"ollama where Hermod runs", spec("ollama", "", "", "llama3.3"), "", SelfHosted},
		{"ollama on the network", spec("ollama", "http://10.1.2.3:11434/v1", "", "llama3.3"), "", SelfHosted},
		{"an ollama cloud model leaves the machine", spec("ollama", "", "", "gpt-oss:120b-cloud"), "", ""},
		{"an ollama cloud tag leaves the machine", spec("ollama", "", "", "glm-4.6:cloud"), SelfHosted, ""},
		{"an ollama cloud model through the compatible API", spec("openai_compatible", "http://localhost:11434/v1", "", "glm-4.6:cloud"), "", ""},
		{"a number is an address, not a name", spec("openai_compatible", "http://134744072/v1", "", "m"), "", ""},
		{"vllm by service name", spec("openai_compatible", "http://vllm:8000/v1", "", "m"), "", SelfHosted},
		{"vllm by cluster name", spec("openai_compatible", "http://vllm.ai.svc.cluster.local/v1", "", "m"), "", SelfHosted},
		{"a private IPv6 address", spec("openai_compatible", "http://[fd00::1]:8000/v1", "", "m"), "", SelfHosted},
		{"a public address", spec("openai_compatible", "http://8.8.8.8/v1", "", "m"), "", ""},
		{"a public name", spec("openai_compatible", "https://llm.example.com/v1", "", "m"), "", ""},
		{"a public name an administrator vouches for", spec("openai_compatible", "https://llm.example.com/v1", "", "m"), SelfHosted, SelfHosted},
		{"a name that only looks private", spec("openai_compatible", "https://internal.example.com/v1", "", "m"), "", ""},
		{"credentials in the address do not choose the host", spec("openai_compatible", "https://localhost@evil.example.com/v1", "", "m"), "", ""},
		{"mimir on the network", spec("mimir", "http://mimir.internal:8080", "", ""), "", SelfHosted},
		{"openai", spec("openai", "", "", "gpt-5"), "", ""},
		{"openai with a data residency contract", spec("openai", "", "", "gpt-5"), "eu", "eu"},

		{"bedrock before a model is chosen", spec("bedrock", "", "eu-central-1", ""), "", "eu-central-1"},
		{"bedrock in its region", spec("bedrock", "", "eu-central-1", "anthropic.claude-sonnet-4-5-20250929-v1:0"), "", "eu-central-1"},
		{"bedrock model with dots in its version", spec("bedrock", "", "eu-central-1", "deepseek.v3.2"), "", "eu-central-1"},
		{"bedrock model of a maker not listed", spec("bedrock", "", "eu-central-1", "newmaker.model-1.5"), "", "eu-central-1"},
		{"bedrock profile across europe", spec("bedrock", "", "eu-central-1", "eu.anthropic.claude-sonnet-4-5-20250929-v1:0"), "", "eu-*"},
		{"bedrock profile across asia pacific", spec("bedrock", "", "ap-southeast-3", "apac.amazon.nova-lite-v1:0"), "", "ap-*"},
		{"bedrock profile everywhere", spec("bedrock", "", "eu-central-1", "global.anthropic.claude-sonnet-4-5-20250929-v1:0"), "", ""},
		{"no declaration makes a global profile stay", spec("bedrock", "", "eu-central-1", "global.anthropic.claude-sonnet-4-5-20250929-v1:0"), "eu-central-1", ""},
		{"bedrock profile across a geography not listed", spec("bedrock", "", "eu-central-1", "latam.anthropic.claude-sonnet-4-5"), "", ""},
		{"bedrock profile by ARN", spec("bedrock", "", "eu-central-1", "arn:aws:bedrock:eu-central-1:1:application-inference-profile/x"), "", ""},
		{"bedrock through its VPC endpoint", spec("bedrock", "https://vpce-1.bedrock-runtime.eu-central-1.vpce.amazonaws.com", "eu-central-1", "amazon.nova-lite-v1:0"), "", "eu-central-1"},
		{"bedrock address of another region", spec("bedrock", "https://bedrock-runtime.us-east-1.amazonaws.com", "eu-central-1", "amazon.nova-lite-v1:0"), "", ""},
		{"bedrock through somebody's proxy", spec("bedrock", "https://proxy.example.com/eu-central-1", "eu-central-1", "amazon.nova-lite-v1:0"), "", ""},

		{"vertex in its region", spec("vertex", "", "europe-west4", "gemini-2.5-flash"), "", "europe-west4"},
		{"vertex across the EU", spec("vertex", "", "eu", "gemini-2.5-flash"), "", "europe-*"},
		{"vertex across the US", spec("vertex", "", "us", "gemini-2.5-flash"), "", "us-*"},
		{"vertex global", spec("vertex", "", "global", "gemini-2.5-flash"), "europe-west4", ""},
	}
	for _, c := range cases {
		if got := Locate(c.spec, c.declared); got != c.want {
			t.Errorf("%s: Locate = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPolicyAllows(t *testing.T) {
	europe := Policy{Restricted: true, Regions: []string{"eu-*", "europe-*"}}
	one := Policy{Restricted: true, Regions: []string{"eu-central-1"}}
	cases := []struct {
		name  string
		p     Policy
		place string
		want  bool
	}{
		{"no rule", Policy{}, "", true},
		{"no rule keeps no list", Policy{Regions: []string{"eu-*"}}, "us-east-1", true},
		{"self-hosted only", Policy{Restricted: true}, SelfHosted, true},
		{"self-hosted only refuses a region", Policy{Restricted: true}, "eu-central-1", false},
		{"unknown is refused", europe, "", false},
		{"a region in the group", europe, "eu-central-1", true},
		{"a whole geography by name", europe, "eu", true},
		{"google's spelling", europe, "europe-west4", true},
		{"a group in the group", europe, "eu-*", true},
		{"another group", europe, "us-*", false},
		{"one region", one, "eu-central-1", true},
		{"a longer name is another region", one, "eu-central-12", false},
		{"one region does not cover the group", one, "eu-*", false},
	}
	for _, c := range cases {
		if got := c.p.Allows(c.place); got != c.want {
			t.Errorf("%s: Allows(%q) = %v, want %v", c.name, c.place, got, c.want)
		}
	}
}

func TestPolicyCheckSaysWhatIsAllowed(t *testing.T) {
	p := Policy{Restricted: true, Regions: []string{"eu-*"}}
	err := p.Check(connect.Spec{Kind: "openai", APIKey: "sk-very-secret", Model: "gpt-5"}, "")
	if err == nil {
		t.Fatal("openai was let through")
	}
	for _, want := range []string{"openai", "self-hosted", "eu-*"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
	if strings.Contains(err.Error(), "secret") {
		t.Errorf("error holds the key: %q", err)
	}
}

func TestValidate(t *testing.T) {
	ok := Connection{Name: "main", Provider: "openai", APIKey: "{{secret.OPENAI}}", Model: "gpt-5"}
	with := func(change func(*Connection)) Settings {
		c := ok
		change(&c)
		return Settings{Connections: []Connection{c}}
	}
	good := map[string]Settings{
		"empty":             {},
		"a key reference":   {Connections: []Connection{ok}},
		"the quoted form":   with(func(c *Connection) { c.APIKey = `{{secret("OPENAI")}}` }),
		"ollama, no key":    with(func(c *Connection) { c.Provider, c.APIKey = "ollama", "" }),
		"bedrock":           with(func(c *Connection) { c.Provider, c.Region = "bedrock", "eu-west-1" }),
		"vertex":            with(func(c *Connection) { c.Provider, c.Region = "vertex", "europe-west4" }),
		"declared location": with(func(c *Connection) { c.DeclaredLocation = "eu-*" }),
		"a rule":            {Residency: Policy{Restricted: true, Regions: []string{"eu-*", "us-east-1"}}},
	}
	for name, s := range good {
		if err := s.Validate(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad := map[string]Settings{
		"no name":                    with(func(c *Connection) { c.Name = "" }),
		"a name with a slash":        with(func(c *Connection) { c.Name = "a/b" }),
		"no provider":                with(func(c *Connection) { c.Provider = "" }),
		"unknown provider":           with(func(c *Connection) { c.Provider = "nope" }),
		"the key itself":             with(func(c *Connection) { c.APIKey = "sk-123" }),
		"a key with text around it":  with(func(c *Connection) { c.APIKey = "sk-{{secret.OPENAI}}" }),
		"a key that reads a message": with(func(c *Connection) { c.APIKey = "{{source.key}}" }),
		"no key":                     with(func(c *Connection) { c.APIKey = "" }),
		"bedrock without a region":   with(func(c *Connection) { c.Provider = "bedrock" }),
		"vertex without a location":  with(func(c *Connection) { c.Provider = "vertex" }),
		"compatible without address": with(func(c *Connection) { c.Provider = "openai_compatible" }),
		"an address from a message":  with(func(c *Connection) { c.BaseURL = "https://{{source.host}}/v1" }),
		"credentials in the address": with(func(c *Connection) { c.BaseURL = "https://u:p@example.com/v1" }),
		"a file address":             with(func(c *Connection) { c.BaseURL = "file:///etc/passwd" }),
		"a negative limit":           with(func(c *Connection) { c.MaxConcurrency = -1 }),
		"a strange location":         with(func(c *Connection) { c.DeclaredLocation = "somewhere nice" }),
		"the same name twice":        {Connections: []Connection{ok, ok}},
		"a region of only a star":    {Residency: Policy{Restricted: true, Regions: []string{"*"}}},
		"a star in the middle":       {Residency: Policy{Restricted: true, Regions: []string{"eu-*-1"}}},
	}
	for name, s := range bad {
		if err := s.Validate(); err == nil {
			t.Errorf("%s was accepted", name)
		} else if strings.Contains(err.Error(), "sk-123") {
			t.Errorf("%s: the error repeats the key: %v", name, err)
		}
	}
}

func TestDeclaredAt(t *testing.T) {
	s := Settings{Connections: []Connection{
		{Name: "plain", BaseURL: "https://other.example.com/v1"},
		{Name: "ours", BaseURL: "https://llm.example.com/v1", DeclaredLocation: SelfHosted},
	}}
	for base, want := range map[string]string{
		"https://LLM.example.com/other": SelfHosted, "https://llm.example.com.evil.net/v1": "",
		"https://other.example.com/v1": "", "": "",
	} {
		if got := s.DeclaredAt(base); got != want {
			t.Errorf("DeclaredAt(%q) = %q, want %q", base, got, want)
		}
	}
}
