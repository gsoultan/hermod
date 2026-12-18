// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package handlers

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Every mutating route must be behind an authorization guard.
//
// RbacMiddleware is well tested now, but a guard only protects the routes it is
// actually attached to. The realistic failure is not the middleware being
// wrong — it is someone adding
//
//	mux.HandleFunc("POST /api/things", h.CreateThing)
//
// next to fifty correctly-guarded siblings and nobody noticing that this one
// says HandleFunc instead of Handle(h.EditorOnly(...)). Reviewing that by eye
// across a dozen files does not scale, so it is checked mechanically.
//
// Every /api/ route is already *authenticated* — AuthMiddleware wraps the whole
// mux and only lets an explicit allowlist through. What this checks is
// *authorization*: whether a state-changing route restricts which role may call
// it. Without a wrapper, a Viewer — the read-only role — could delete the log
// store, register schemas and create, rename or delete workers.
//
// The rule: a route that changes state (POST, PUT, PATCH, DELETE) must either
// be wrapped in an authorization guard, or appear below with the reason it is
// not. GET routes are read paths and out of scope.
// ---------------------------------------------------------------------------

// publicMutatingRoutes are the state-changing routes that are unauthenticated
// on purpose. Each needs a reason, and the list is deliberately short: adding
// to it is a security decision, not a formality.
// unguardedMutatingRoutes are the state-changing routes with no route-level
// guard, each with the reason. Three kinds are legitimate:
//
//   - pre-auth: the request is what establishes the session, so it cannot
//     require one;
//   - self-service: the handler restricts the action to the caller's own
//     record, which a role wrapper cannot express;
//   - agent: worker processes call it with their own credentials, so a
//     human-role wrapper would break the data plane.
//
// Anything else is a gap. Adding an entry here is a security decision.
var unguardedMutatingRoutes = map[string]string{
	// pre-auth
	"POST /api/login":                             "issues the session; cannot require one",
	"POST /api/auth/2fa/login":                    "second factor of that same login",
	"POST /api/auth/2fa/setup/pending":            "enrolment during login, before a session exists",
	"POST /api/auth/2fa/verify/pending":           "enrolment during login, before a session exists",
	"POST /api/forgot-password":                   "unauthenticated by nature",
	"POST /api/config/setup":                      "first-run wizard; no admin exists yet to authorize it",
	"POST /api/config/database":                   "first-run wizard; guarded by IsFirstRun instead",
	"POST /api/webhooks/{path...}":                "public ingestion endpoint; authenticated by its own token",
	"POST /api/forms/{path...}":                   "public form submission",
	"POST /api/ml/serve/{vhost}/{name}":           "public model serving; authenticated by the model's own serving key",
	"POST /api/ml/serve/{vhost}/{name}/recommend": "public recommendation serving; authenticated by the model's own serving key",
	"POST /api/ml/serve/{vhost}/jobs/{id}/cancel": "public model serving; authenticated by the serving key of the job's own model",
	"POST /api/chat/{path...}":                    "public chat endpoint; authenticated by the source's API key, widget key and origin, or Slack/Telegram signature",
	"POST /api/environments/pair":                 "pre-auth: redeems a one-time pairing code an admin issued; the code is the credential",

	// linked environments: authenticated by the peer token in the handler
	"POST /api/environments/peer/check":        "a linked environment asks whether a workflow would land; answers a peer token only",
	"POST /api/environments/peer/promotions":   "a linked environment submits a promotion; it waits for an admin's approval here",
	"POST /api/environments/peer/releases":     "a linked environment submits a release of workflows; it waits for an admin's approval here",
	"DELETE /api/environments/peer/self":       "a linked environment revokes its own peer token",
	"POST /api/environments/peer/decisions":    "a linked environment relays an admin's decision on a promotion it sent; refused unless this instance lets that peer decide",
	"POST /api/environments/peer/vhosts":       "a linked environment adds a vhost to its connection; issued only as its connection allows, or held for an admin here",
	"POST /api/environments/peer/vhost-rename": "a linked environment asks to rename the one vhost its token sends into; applied only when that vhost's releases need no approval, otherwise held for an admin here",

	// self-service: the handler checks caller identity, not role
	"PUT /api/me":                      "a user editing their own profile",
	"PUT /api/users/{id}/password":     "handler allows administrators or the user themselves",
	"POST /api/auth/2fa/setup":         "enrolling the caller's own second factor",
	"POST /api/auth/2fa/verify":        "verifying the caller's own second factor",
	"POST /api/auth/2fa/disable":       "disabling the caller's own second factor",
	"POST /api/auth/generate-password": "returns a random string; touches no state",
	"POST /api/logout":                 "expires the caller's own session cookie; every role may end its own session",
	"POST /api/ui-errors":              "every role reports its own browser's errors; writes only a log line and a counter, rate limited",

	// agent paths: called by worker processes, not humans
	"POST /api/workers/{id}/heartbeat": "UpdateWorkerHeartbeat answers the worker itself or an Administrator",
	"POST /api/worker/ai/check":        "worker agents ask whether a model call is within the vhost's AI budget; answers a worker token only",
	"POST /api/worker/ai/usage":        "worker agents report a model call's tokens; answers a worker token only",

	// in-handler role checks (see the named handler)
	"POST /api/workers/{id}/start":                  "StartWorker checks RoleAdministrator itself",
	"POST /api/workers/{id}/shutdown":               "ShutdownWorker checks RoleAdministrator itself",
	"PUT /api/config/crypto":                        "infra handlers check RoleAdministrator themselves",
	"PUT /api/config/secrets":                       "infra handlers check RoleAdministrator themselves",
	"PUT /api/config/state":                         "infra handlers check RoleAdministrator themselves",
	"PUT /api/config/storage":                       "infra handlers check RoleAdministrator themselves",
	"PUT /api/config/observability":                 "infra handlers check RoleAdministrator themselves",
	"POST /api/config/databases":                    "infra handlers check RoleAdministrator themselves",
	"POST /api/config/database/test":                "infra handlers check RoleAdministrator themselves",
	"PUT /api/settings":                             "infra handlers check RoleAdministrator themselves",
	"POST /api/settings/test":                       "infra handlers check RoleAdministrator themselves",
	"POST /api/settings/test-config":                "infra handlers check RoleAdministrator themselves",
	"POST /api/backup/import":                       "infra handlers check RoleAdministrator themselves",
	"POST /api/mesh/clusters":                       "infra handlers check RoleAdministrator themselves",
	"POST /api/utils/token":                         "infra handlers check RoleAdministrator themselves",
	"POST /api/graphql/{path...}":                   "proxies to the GraphQL handler, which applies its own auth",
	"POST /api/workflows/{id}/nodes/{node_id}/test": "read-only node simulation; runs nothing persistent",
	"POST /api/workflows/{id}/test":                 "simulates the saved workflow, never a caller's graph; SQL is rolled back and no sink, approval or Redis write is made",
}

// routeRegistration matches mux.HandleFunc("POST /api/x", ...) and
// mux.Handle("POST /api/x", ...).
var routeRe = regexp.MustCompile(`mux\.(Handle|HandleFunc)\(\s*"([A-Z]+)\s+([^"]+)"\s*,\s*([^\n]*)`)

func TestEveryMutatingRouteIsGuarded(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatalf("resolving repo root: %v", err)
	}

	var unguarded []string
	seen := 0

	err = filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)

		for _, m := range routeRe.FindAllStringSubmatch(string(src), -1) {
			method, route, handler := m[2], m[3], m[4]
			switch method {
			case "GET", "HEAD", "OPTIONS":
				continue // read paths
			}
			seen++

			key := method + " " + route
			if _, public := unguardedMutatingRoutes[key]; public {
				continue
			}
			// Guarded if the handler expression runs through an authorization
			// wrapper.
			if strings.Contains(handler, "EditorOnly") ||
				strings.Contains(handler, "AdminOnly") ||
				strings.Contains(handler, "OperatorOnly") ||
				strings.Contains(handler, "AgentOnly") ||
				strings.Contains(handler, "RbacMiddleware") {
				continue
			}
			unguarded = append(unguarded, fmt.Sprintf("%s  (%s)", key, rel))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking internal/: %v", err)
	}

	if seen == 0 {
		t.Fatal("found no mutating routes; the scanner is broken, not the code")
	}
	t.Logf("checked %d mutating routes", seen)

	if len(unguarded) > 0 {
		sort.Strings(unguarded)
		t.Errorf("%d mutating route(s) are registered without an authorization guard.\n"+
			"Wrap them in h.EditorOnly / h.AdminOnly, or — if the route is genuinely public —\n"+
			"add it to unguardedMutatingRoutes with the reason:\n  %s",
			len(unguarded), strings.Join(unguarded, "\n  "))
	}
}

// TestUnguardedRouteListIsHonest keeps the exemption list from rotting
// into a place where guards go to be forgotten: every entry must correspond to
// a route that actually exists.
func TestUnguardedRouteListIsHonest(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatalf("resolving repo root: %v", err)
	}

	registered := map[string]bool{}
	err = filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range routeRe.FindAllStringSubmatch(string(src), -1) {
			registered[m[2]+" "+m[3]] = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking internal/: %v", err)
	}

	for route := range unguardedMutatingRoutes {
		if !registered[route] {
			t.Errorf("unguardedMutatingRoutes lists %q, which is not registered anywhere; "+
				"stale exemptions hide real gaps", route)
		}
	}
}

// TestEveryRouteNamingAWorkflowIsHeldToItsVHost is the same idea for the other
// half of authorization. A role says what a caller may do; a vhost says to
// what. Reading one workflow checked its vhost and nothing that changed,
// started, stopped or deleted one did, each handler having been written without
// the check -- so an Editor of one vhost could delete another's workflows.
//
// A route with a workflow's id in its path must run through inVHost, which
// makes that check before the handler is reached, or through AgentOnly, which
// answers the workers that run workflows of every vhost.
func TestEveryRouteNamingAWorkflowIsHeldToItsVHost(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatalf("resolving repo root: %v", err)
	}
	src, err := os.ReadFile(filepath.Join(root, "internal/workflow/transport/http/workflow.go"))
	if err != nil {
		t.Fatalf("reading the workflow routes: %v", err)
	}

	var open []string
	seen := 0
	for _, m := range routeRe.FindAllStringSubmatch(string(src), -1) {
		method, route, handler := m[2], m[3], m[4]
		if !strings.Contains(route, "/{id}") && !strings.Contains(route, "/{export_id}") {
			continue
		}
		if strings.HasPrefix(route, "/api/workspaces/") {
			continue // a workspace is not in a vhost
		}
		seen++
		if strings.Contains(handler, "inVHost") || strings.Contains(handler, "AgentOnly") {
			continue
		}
		open = append(open, method+" "+route)
	}
	if seen == 0 {
		t.Fatal("found no routes naming a workflow; the scanner is broken, not the code")
	}
	if len(open) > 0 {
		sort.Strings(open)
		t.Errorf("%d route(s) name a workflow without checking the caller's vhost; wrap the "+
			"handler in h.inVHost:\n  %s", len(open), strings.Join(open, "\n  "))
	}
}
