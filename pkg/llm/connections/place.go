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
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/gsoultan/hermod/pkg/llm/connect"
)

// SelfHosted is the place of an AI server on the operator's own network.
const SelfHosted = "self-hosted"

// ValidPlace reports whether s can name where data is handled.
func ValidPlace(s string) bool {
	return s == SelfHosted || placePattern.MatchString(s)
}

// Locate says where a call over s is handled: SelfHosted, a region
// (eu-central-1), a group of regions the provider may pick from (eu-*), or ""
// when that cannot be told. declared is what an administrator says about the
// connection; it answers for an address that says nothing, and never for a
// model id that is known to leave.
//
// Self-hosted means the address is on a private network. What a server there
// does with a request -- a gateway passing it on, for one -- is not visible
// from here.
func Locate(s connect.Spec, declared string) string {
	place, leaves := locate(s)
	if place == "" && !leaves {
		return declared
	}
	return place
}

// locate works the place out from the connection alone. leaves reports a
// model that the provider is known to run elsewhere, which no declaration
// about the connection covers.
func locate(s connect.Spec) (place string, leaves bool) {
	switch kind := connect.Normalise(s.Kind); kind {
	case "bedrock":
		if s.BaseURL != "" && !regionalHost(s.BaseURL, s.Region, ".amazonaws.com", ".amazonaws.com.cn", ".api.aws") {
			_, leaves = bedrockPlace(s.Region, s.Model)
			return "", leaves
		}
		return bedrockPlace(s.Region, s.Model)
	case "vertex":
		return vertexPlace(s.BaseURL, s.Region)
	default:
		private := s.BaseURL != "" && privateAddress(s.BaseURL) || s.BaseURL == "" && kind == "ollama"
		if (private || kind == "ollama") && ollamaCloudModel(s.Model) {
			return "", true
		}
		if private {
			return SelfHosted, false
		}
		return "", false
	}
}

// vertexPlace is where Vertex AI runs a call in location. The global endpoint
// may use any region.
func vertexPlace(baseURL, location string) (place string, leaves bool) {
	switch location {
	case "", "global":
		return "", true
	case "eu":
		place = "europe-*"
	case "us":
		place = "us-*"
	default:
		place = location
	}
	if baseURL != "" && !regionalHost(baseURL, location, ".googleapis.com", ".goog") {
		return "", false
	}
	return place, false
}

// ollamaCloudModel reports a model an Ollama server passes on to ollama.com
// instead of running: its tag is "cloud" or ends in "-cloud".
func ollamaCloudModel(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return strings.HasSuffix(m, ":cloud") || strings.HasSuffix(m, "-cloud")
}

// bedrockGeographies are the prefixes of Bedrock's cross-region inference
// profiles, and the regions each may run a call in, whichever is called.
var bedrockGeographies = map[string]string{
	"us": "us-*", "us-gov": "us-gov-*", "eu": "eu-*", "apac": "ap-*", "jp": "ap-northeast-*",
	"au": "ap-southeast-*", "in": "ap-south-*", "ca": "ca-*",
}

// bedrockMakers start the id of a model that runs in the region called.
// Anything else before one of them is a geography.
var bedrockMakers = []string{
	"ai21", "amazon", "anthropic", "cohere", "deepseek", "google", "luma", "meta", "minimax", "mistral",
	"moonshot", "moonshotai", "nvidia", "openai", "qwen", "stability", "twelvelabs", "writer", "zai",
}

// bedrockPlace is where Bedrock runs model when called in region. A bare
// model id stays in the region; a cross-region profile's prefix widens it. An
// ARN can name a profile over any regions, so it says nothing.
func bedrockPlace(region, model string) (place string, leaves bool) {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return region, false // no model chosen yet, and no call without one
	}
	if strings.HasPrefix(m, "arn:") {
		return "", true
	}
	first, rest, _ := strings.Cut(m, ".")
	second, _, _ := strings.Cut(rest, ".")
	if slices.Contains(bedrockMakers, first) {
		return region, false
	}
	if place, ok := bedrockGeographies[first]; ok {
		return place, false
	}
	if first == "global" || slices.Contains(bedrockMakers, second) {
		return "", true
	}
	return region, false
}

// regionalHost reports whether rawURL's host belongs to a provider (one of
// its domains) and names region.
func regionalHost(rawURL, region string, domains ...string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || region == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if !slices.ContainsFunc(domains, func(d string) bool { return strings.HasSuffix(host, d) }) {
		return false
	}
	return slices.ContainsFunc(strings.Split(host, "."), func(label string) bool {
		return label == region || label == region+"-aiplatform" || label == "aiplatform-"+region
	})
}

// privateSuffixes end host names that only a private network resolves.
var privateSuffixes = []string{".localhost", ".local", ".internal", ".lan", ".home.arpa", ".svc"}

// carrierNAT is the shared address space of RFC 6598, which overlay networks
// use; netip does not count it as private.
var carrierNAT = netip.MustParsePrefix("100.64.0.0/10")

// privateAddress reports whether rawURL's host is on a private network, by
// its address or by a name that no public DNS serves. A name is never looked
// up: what it resolves to can change after the check.
func privateAddress(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || carrierNAT.Contains(ip)
	}
	if !strings.Contains(host, ".") {
		// A container, service or machine name -- but not a number, which is
		// an address in a spelling (2130706433) that netip does not read.
		return host[0] < '0' || host[0] > '9'
	}
	return slices.ContainsFunc(privateSuffixes, func(s string) bool { return strings.HasSuffix(host, s) })
}
