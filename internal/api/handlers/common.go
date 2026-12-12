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
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/ai"
	"github.com/gsoultan/hermod/internal/config"
	"github.com/gsoultan/hermod/internal/engine/registry"
	"github.com/gsoultan/hermod/internal/storage"
	agenttunnel "github.com/gsoultan/hermod/pkg/agent/tunnel"
	"github.com/gsoultan/hermod/pkg/infra/filestorage"
)

type WorkerUpdater interface {
	SetStorage(s storage.Storage)
	// RequestShutdown asks an in-process worker whose GUID matches id to begin
	// a graceful shutdown. It is a no-op for workers with a different identity.
	RequestShutdown(id string)
}

type Handler struct {
	Storage    storage.Storage
	LogStorage storage.Storage
	Registry   *registry.Registry

	// Worker is set once at construction and again, on a first run, when setup
	// finally provides a database. Assign it directly only before the server is
	// serving; afterwards go through SetWorker/CurrentWorker, which hold
	// workerMu — the second assignment happens on a request goroutine while
	// other handlers are reading.
	workerMu sync.RWMutex
	Worker   WorkerUpdater

	AI          *ai.SelfHealingService
	Config      *config.Config
	ConfigPath  string
	FileStorage filestorage.Storage

	// OnSetupComplete, if set, is called once first-run setup has opened the
	// database, with the storage it opened.
	//
	// A first run has no database, so the process starts with no worker —
	// shouldStartWorker requires the install to be complete at process start.
	// Rather than teach a handler how to build one (it would need the process
	// context and cancel func), main supplies this callback and keeps ownership
	// of the lifecycle. Setup only announces that a database now exists.
	OnSetupComplete func(storage.Storage)

	// VHostRenamed, if set, is called after a vhost was renamed, with the
	// old and new names and who renamed it: the environment links, pairings
	// and rules kept under the old name follow it, and the instances those
	// links promote to are asked to rename theirs. main sets it to the
	// environment service's.
	VHostRenamed func(ctx context.Context, from, to, by string) error

	// StoreMu guards concurrent reads/writes to storage during hot-swap.
	StoreMu sync.RWMutex

	// readiness debounce state
	ReadyMu            sync.Mutex
	LastReadyStatus    bool
	LastReadyStatusSet bool
	LastReadyStatusAt  time.Time

	// Common state for middleware
	FormRateLimit sync.Map
	RateLimitOnce sync.Once
	RateLimitQuit chan struct{}

	// LoginAttempts tracks failed login attempts keyed by username+client IP
	// to enforce account lockout after too many failures.
	LoginAttempts sync.Map

	// DrainingWorkers tracks worker IDs for which an administrator has requested
	// a graceful shutdown. Workers learn of the request when they poll their own
	// record (the flag is surfaced as storage.Worker.Draining on API responses).
	DrainingWorkers sync.Map

	// Revoker ends sessions before their token expires. Lazily initialised by
	// SessionRevoker so a zero-value Handler — which the tests use throughout —
	// still authenticates rather than panicking.
	Revoker     *Revoker
	revokerOnce sync.Once

	// revocationMu guards the refresher's stop function. The refresher is
	// started explicitly by whoever builds the Handler, not by the lazy getter.
	revocationMu   sync.Mutex
	stopRevocation func()
}

// SessionRevoker returns the handler's revoker, creating it on first use.
//
// It is wired to the state store when there is one, so a revocation reaches
// other instances; without one it still revokes locally, which is the whole
// deployment in the default single-instance case.
func (h *Handler) SessionRevoker() *Revoker {
	h.revokerOnce.Do(func() {
		if h.Revoker != nil {
			return
		}
		// The registry owns the configured state store; take it from there
		// rather than adding a second way to hold the same thing.
		var store hermod.StateStore
		if h.Registry != nil {
			store = h.Registry.StateStore()
		}
		h.Revoker = NewRevoker(store)
	})
	return h.Revoker
}

// MarkWorkerDraining records that a graceful shutdown has been requested for the
// given worker so the next time it polls its own record it begins draining.
func (h *Handler) MarkWorkerDraining(id string) {
	h.DrainingWorkers.Store(id, true)
}

// IsWorkerDraining reports whether a graceful shutdown has been requested for
// the given worker.
func (h *Handler) IsWorkerDraining(id string) bool {
	_, ok := h.DrainingWorkers.Load(id)
	return ok
}

// ClearWorkerDraining removes any pending shutdown request for the given worker.
func (h *Handler) ClearWorkerDraining(id string) {
	h.DrainingWorkers.Delete(id)
}

const (
	// MaxLoginAttempts is the number of consecutive failed login attempts
	// allowed before an account/IP combination is temporarily locked out.
	MaxLoginAttempts = 5

	// LoginLockoutDuration is how long a locked account/IP must wait before
	// it is allowed to attempt logging in again.
	LoginLockoutDuration = 15 * time.Minute

	// LoginAttemptWindow is the period of inactivity after which the failed
	// attempt counter is reset automatically.
	LoginAttemptWindow = 15 * time.Minute
)

// LoginAttempt holds the failed-login bookkeeping for a single key.
type LoginAttempt struct {
	Mu          sync.Mutex
	Failures    int
	LockedUntil time.Time
	LastFailure time.Time
}

type contextKey string

const (
	UserContextKey contextKey = "user"
)

func SameSiteFromEnv() http.SameSite {
	s := os.Getenv("HERMOD_COOKIE_SAMESITE")
	switch strings.ToLower(s) {
	case "lax":
		return http.SameSiteLaxMode
	case "none":
		return http.SameSiteNoneMode
	case "strict":
		return http.SameSiteStrictMode
	default:
		return http.SameSiteStrictMode
	}
}

func (h *Handler) JsonError(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// MaxListPageSize is the largest page a list endpoint returns. The UI never
// asks for more, and without a ceiling ?limit= is how one request reads a
// whole table into memory.
const MaxListPageSize = 1000

func (h *Handler) ParseCommonFilter(r *http.Request) storage.CommonFilter {
	f := storage.CommonFilter{
		Page:   1,
		Limit:  100,
		Search: r.URL.Query().Get("search"),
		VHost:  r.URL.Query().Get("vhost"),
		// workspace_id is parsed here rather than per-handler so sources and
		// sinks get it too. Both carry the column and both index it, but only
		// the workflow list ever read the parameter, so the other two could
		// never be filtered by workspace.
		WorkspaceID: r.URL.Query().Get("workspace_id"),
	}

	// "none" is the unassigned view, not a workspace whose id is "none".
	if f.WorkspaceID == "none" {
		f.WorkspaceID = ""
		f.WithoutWorkspace = true
	}

	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 0 {
		f.Page = p
	}
	if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 {
		f.Limit = min(l, MaxListPageSize)
	}

	return f
}

func (h *Handler) GetRoleAndVHosts(r *http.Request) (storage.Role, []string) {
	if u, ok := r.Context().Value(UserContextKey).(*storage.User); ok {
		return u.Role, u.VHosts
	}
	return "", nil
}

// AllowConnectorVHost reports whether the caller may build a connector for
// vhost, which resolves that vhost's secrets. It writes a 403 when not. Test,
// Discover, Sample, Browse and Query take a connector config from the request,
// and the vhost in it decides whose secrets its references read: it is the
// one part of that config the caller must be entitled to.
func (h *Handler) AllowConnectorVHost(w http.ResponseWriter, r *http.Request, vhost string) bool {
	role, vhosts := h.GetRoleAndVHosts(r)
	if role == "" || role == storage.RoleAdministrator || h.HasVHostAccess(vhost, vhosts) {
		return true
	}
	h.JsonError(w, "Forbidden: no access to vhost "+vhost, http.StatusForbidden)
	return false
}

// MayUseVHost reports whether the caller may work in vhost: an Administrator
// may in all of them, anyone else in the ones they were given. A request with
// no user is one the server made itself.
func (h *Handler) MayUseVHost(r *http.Request, vhost string) bool {
	role, vhosts := h.GetRoleAndVHosts(r)
	return role == "" || role == storage.RoleAdministrator || h.HasVHostAccess(vhost, vhosts)
}

// IsWorkerPrincipal reports whether u is a worker process that authenticated
// with its worker token, not a person with a session.
func IsWorkerPrincipal(u *storage.User) bool {
	return u != nil && strings.HasPrefix(u.ID, "worker:")
}

// AgentOnly guards a route that worker processes report to. It answers a
// worker and, so the same thing can be done by hand in an emergency, an
// Administrator. A worker is given the Editor role so that it can read what it
// runs; without this guard that made every such route open to every session.
func (h *Handler) AgentOnly(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := r.Context().Value(UserContextKey).(*storage.User)
		if !ok {
			h.JsonError(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if user.Role != storage.RoleAdministrator && !IsWorkerPrincipal(user) {
			h.JsonError(w, "Forbidden", http.StatusForbidden)
			return
		}
		next(w, r)
	})
}

func (h *Handler) HasVHostAccess(vhost string, allowedVHosts []string) bool {
	if vhost == "" || vhost == "all" || vhost == "default" {
		return true
	}
	for _, av := range allowedVHosts {
		if av == vhost || av == "*" {
			return true
		}
	}
	return false
}

// isWebhookHistoryPath reports whether path is the stored history of what
// webhooks received, or the replay of one entry of it. Both live under
// /api/webhooks/, which is public because a webhook's sender has no session;
// these two are read by people, and need one.
func isWebhookHistoryPath(path string) bool {
	const history = "/api/webhooks/requests"
	if path == history {
		return true
	}
	rest, ok := strings.CutPrefix(path, history+"/")
	if !ok {
		return false
	}
	id, ok := strings.CutSuffix(rest, "/replay")
	return ok && id != "" && !strings.Contains(id, "/")
}

func (h *Handler) AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		// Public paths
		//
		// The pre-auth 2FA endpoints are intentionally public: the user has
		// successfully passed username/password but does not yet hold a session.
		// They authenticate themselves using the short-lived signed "pending"
		// token issued by /api/login, so they must not require a session cookie.
		if path == "/" || path == "/index.html" || path == "/setup" ||
			path == "/api/login" || path == "/api/forgot-password" ||
			path == "/api/auth/2fa/login" ||
			path == "/api/auth/2fa/setup/pending" ||
			path == "/api/auth/2fa/verify/pending" ||
			path == "/api/config/status" || path == "/api/version" ||
			(strings.HasPrefix(path, "/api/webhooks/") && !isWebhookHistoryPath(path)) ||
			strings.HasPrefix(path, "/api/forms/") ||
			// A chat source's API key, widget key, Slack signing secret or
			// Telegram secret token is this endpoint's credential, checked by
			// the handler (internal/chat/transport/http).
			strings.HasPrefix(path, "/api/chat/") ||
			// A model's serving key is this endpoint's credential, checked by
			// the handler (internal/ml/transport/http Serve).
			strings.HasPrefix(path, "/api/ml/serve/") ||
			// A linked environment authenticates with its peer token, and
			// /pair with a one-time pairing code, both checked by the handler
			// (internal/environment/transport/http).
			path == "/api/environments/pair" ||
			strings.HasPrefix(path, "/api/environments/peer/") ||
			strings.HasPrefix(path, "/forms/") ||
			// hermod-agent's WebSocket tunnel: the agent token inside the
			// stream is its credential, checked by AgentService.
			path == agenttunnel.Path ||
			path == "/livez" || path == "/readyz" {
			next.ServeHTTP(w, r)
			return
		}

		// /metrics is open by default, because that is what a Prometheus scrape
		// target normally is and requiring a session cookie would break every
		// scraper. But the metrics carry workflow_id, source_id and worker_id
		// labels, so an unauthenticated read maps the deployment — how many
		// pipelines there are, what they are called, and which are failing.
		//
		// Setting HERMOD_METRICS_TOKEN closes it without changing anything for
		// operators who have not opted in. The health probes above stay open
		// deliberately: a token covering them would make the kubelet fail every
		// probe and restart the pod on a loop.
		if path == "/metrics" {
			if token := os.Getenv("HERMOD_METRICS_TOKEN"); token != "" {
				presented := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
				// Constant time: the comparison is against a secret, and a
				// scrape endpoint is as good an oracle as any other.
				if subtle.ConstantTimeCompare([]byte(presented), []byte(token)) != 1 {
					http.Error(w, "Unauthorized", http.StatusUnauthorized)
					return
				}
			}
			next.ServeHTTP(w, r)
			return
		}

		// Allow all non-API routes without authentication so the SPA and static assets can load.
		// API endpoints remain protected below.
		if !strings.HasPrefix(path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}

		// Initial setup: allow creating the very first user without authentication
		// Only when DB is configured and there are currently no users.
		if r.Method == http.MethodPost && path == "/api/users" {
			// Ensure DB configured first (handled in setup step 1)
			if config.IsDBConfigured() && h.Storage != nil {
				if _, total, err := h.Storage.ListUsers(r.Context(), storage.CommonFilter{Limit: 1}); err == nil && total == 0 {
					next.ServeHTTP(w, r)
					return
				}
			}
		}

		// Allow unauthenticated access to DB config and setup-related endpoints only during initial setup.
		if h.IsFirstRun(r.Context()) {
			if r.Method == http.MethodPost && (path == "/api/config/database" || path == "/api/config/database/test" || path == "/api/config/databases" || path == "/api/settings/test" || path == "/api/settings/test-config" || path == "/api/users") {
				next.ServeHTTP(w, r)
				return
			}
		}

		// Allow one-shot setup endpoint only during first run; otherwise return Unauthorized
		if r.Method == http.MethodPost && path == "/api/config/setup" {
			if h.IsFirstRun(r.Context()) {
				next.ServeHTTP(w, r)
				return
			}
			h.JsonError(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		tokenString, fromQuery, ok := extractSessionToken(r)

		// No credential in the URL on a UI stream endpoint. The browser already
		// sends the session cookie on the handshake, so a token here is either
		// the old code path or someone replaying one out of a log.
		if ok && fromQuery && isUIStreamPath(path) {
			h.JsonError(w, "Unauthorized: authenticate streams with the session cookie, not a query parameter", http.StatusUnauthorized)
			return
		}

		if !ok {
			// Fallback: allow worker token authentication for non-setup API calls
			// Workers authenticate using the X-Worker-Token header.
			if workerToken := r.Header.Get("X-Worker-Token"); workerToken != "" && h.Storage != nil {
				// Master Key Bypass
				masterKey := os.Getenv("HERMOD_MASTER_KEY")
				if masterKey != "" && workerToken == masterKey {
					// Build a minimal user context with Administrator role for testing/emergency
					user := storage.User{
						ID:       "worker:master",
						Username: "worker:master",
						Role:     storage.RoleAdministrator,
						VHosts:   []string{"*"},
					}
					ctx := context.WithValue(r.Context(), UserContextKey, &user)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}

				// Find a worker with the provided token. This is a simple linear scan; acceptable for typical small worker counts.
				if workers, _, err := h.Storage.ListWorkers(r.Context(), storage.CommonFilter{Limit: -1}); err == nil {
					for _, wkr := range workers {
						// Constant-time comparison to avoid leaking the token via timing.
						if wkr.Token != "" && subtle.ConstantTimeCompare([]byte(wkr.Token), []byte(workerToken)) == 1 {
							// Build a minimal user context with Editor role and full vhost access.
							user := storage.User{
								ID:       "worker:" + wkr.ID,
								Username: "worker:" + wkr.Name,
								Role:     storage.RoleEditor,
								VHosts:   []string{"*"},
							}
							ctx := context.WithValue(r.Context(), UserContextKey, &user)
							next.ServeHTTP(w, r.WithContext(ctx))
							return
						}
					}
				}
			}
			h.JsonError(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		dbCfg, err := config.LoadDBConfig()
		if err != nil {
			h.JsonError(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		if strings.TrimSpace(dbCfg.JWTSecret) == "" {
			// Never validate tokens against an empty secret.
			h.JsonError(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}

		claims, err := parseSessionClaims(tokenString, []byte(dbCfg.JWTSecret))
		if err != nil {
			h.JsonError(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		// CSRF, for cookie-authenticated state changes only.
		//
		// The cookie is the forgeable case: a browser attaches it to whatever
		// cross-site request it was tricked into making. A request that
		// authenticated by header is not forgeable — an attacker cannot set
		// Authorization cross-origin — so enforcing there would break every
		// CLI, worker and integration for no security gain.
		//
		// Enforced after the session is validated so an unauthenticated request
		// still gets 401 rather than a confusing 403.
		if authenticatedByCookie(r) && isStateChanging(r.Method) && !checkCSRF(r) {
			h.JsonError(w,
				"Forbidden: missing or invalid CSRF token. Send the "+CSRFCookieName+
					" cookie value in the "+CSRFHeaderName+" header.",
				http.StatusForbidden)
			return
		}

		// A valid signature is not enough: the session may have been ended
		// before its token expires. This is a map lookup, not a store read —
		// see revocation.go for why that matters here.
		if h.SessionRevoker().IsRevoked(claims) {
			h.JsonError(w, "Unauthorized: session has been revoked", http.StatusUnauthorized)
			return
		}

		// Slide the session forward on activity. The short TTL is what limits a
		// stolen token's usefulness; renewing here is what stops it limiting a
		// legitimate user's working day.
		h.maybeRenewSession(w, r, claims, tokenString)

		// Use claims to build user context (avoids DB hit and dependency in tests)
		user := storage.User{
			ID:       claims.UserID,
			Username: claims.Username,
			Role:     storage.Role(claims.Role),
			VHosts:   claims.VHosts,
		}

		ctx := context.WithValue(r.Context(), UserContextKey, &user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (h *Handler) RbacMiddleware(requiredRole storage.Role) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Bypass RBAC during initial setup
			if h.IsFirstRun(r.Context()) {
				next.ServeHTTP(w, r)
				return
			}

			user, ok := r.Context().Value(UserContextKey).(*storage.User)
			if !ok {
				h.JsonError(w, "Unauthorized", http.StatusUnauthorized)
				return
			}

			// Each role can do what the roles below it can. A role that is not
			// one of the defined ones is allowed nothing, rather than slipping
			// past a check that only singled out Viewer.
			if !user.Role.Allows(requiredRole) {
				h.JsonError(w, "Forbidden", http.StatusForbidden)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func (h *Handler) AdminOnly(next http.HandlerFunc) http.Handler {
	return h.RbacMiddleware(storage.RoleAdministrator)(next)
}

func (h *Handler) EditorOnly(next http.HandlerFunc) http.Handler {
	return h.RbacMiddleware(storage.RoleEditor)(next)
}

// OperatorOnly guards a route an Operator may use: running a workflow without
// changing it (turning it on or off, replaying a run or a dead letter).
// Editors and Administrators pass it too; a Viewer does not.
func (h *Handler) OperatorOnly(next http.HandlerFunc) http.Handler {
	return h.RbacMiddleware(storage.RoleOperator)(next)
}

func (h *Handler) RecoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				h.JsonError(w, "Internal Server Error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) StoreGuardMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Avoid holding a read lock for endpoints that may need to acquire a write lock
		// to replace the storage during initial setup. Holding the RLock for the entire
		// request would deadlock when those handlers attempt to Lock().
		// Safe to bypass here because these endpoints manage storage initialization atomically.
		path := r.URL.Path
		if r.Method == http.MethodPost && (path == "/api/config/setup" || path == "/api/config/database") {
			next.ServeHTTP(w, r)
			return
		}

		h.StoreMu.RLock()
		defer h.StoreMu.RUnlock()
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) SecurityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-XSS-Protection", "1; mode=block")

		csp := os.Getenv("HERMOD_CSP")
		if csp == "" {
			csp = "default-src 'self'; script-src 'self' https://static.cloudflareinsights.com; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self' https://cloudflareinsights.com ws: wss:;"
			if os.Getenv("HERMOD_ENV") == "production" {
				csp = "default-src 'self'; script-src 'self' https://static.cloudflareinsights.com; style-src 'self'; img-src 'self' data:; connect-src 'self' https://cloudflareinsights.com ws: wss:;"
			}
		}
		w.Header().Set("Content-Security-Policy", csp)

		next.ServeHTTP(w, r)
	})
}

// allowedCORSOrigins returns the configured cross-origin allow-list parsed from
// the HERMOD_ALLOWED_ORIGINS environment variable (comma-separated). When empty,
// cross-origin credentialed requests are denied by default (same-origin only).
func allowedCORSOrigins() []string {
	raw := strings.TrimSpace(os.Getenv("HERMOD_ALLOWED_ORIGINS"))
	if raw == "" {
		return nil
	}
	var out []string
	for o := range strings.SplitSeq(raw, ",") {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
		}
	}
	return out
}

// isCORSOriginAllowed performs an exact, case-insensitive match of the request
// origin against the configured allow-list. A "*" entry allows any origin but,
// per the Fetch spec, credentials are then disabled by the caller.
func isCORSOriginAllowed(origin string, allowed []string) (ok bool, wildcard bool) {
	for _, a := range allowed {
		if a == "*" {
			return true, true
		}
		if strings.EqualFold(a, origin) {
			return true, false
		}
	}
	return false, false
}

func (h *Handler) CorsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			// Origin varies the response, so advertise it to caches/proxies.
			w.Header().Add("Vary", "Origin")
			if allowed, wildcard := isCORSOriginAllowed(origin, allowedCORSOrigins()); allowed {
				if wildcard {
					// Wildcard origins cannot be combined with credentials.
					w.Header().Set("Access-Control-Allow-Origin", "*")
				} else {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Access-Control-Allow-Credentials", "true")
				}
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
			}
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

type SessionClaims struct {
	UserID   string   `json:"id"`
	Username string   `json:"username"`
	Role     string   `json:"role"`
	VHosts   []string `json:"vhosts"`

	// TokenID names this specific session so it can be revoked on its own.
	// Empty on tokens issued before revocation existed; those are reachable
	// only through RevokeUser, which matches on SessionStart instead.
	TokenID string `json:"jti,omitempty"`

	// SessionStart is when the original login happened, carried across sliding
	// renewals. It is what RevokeUser compares against, and what stops a
	// whole-user revocation from also invalidating the login that follows it.
	SessionStart time.Time `json:"-"`

	jwt.RegisteredClaims
}

// UnmarshalJSON decodes SessionStart from the numeric "sst" claim, which the
// standard unmarshaller cannot map onto a time.Time.
func (c *SessionClaims) UnmarshalJSON(data []byte) error {
	type alias SessionClaims // avoid recursing into this method
	aux := struct {
		SessionStart *float64 `json:"sst"`
		*alias
	}{alias: (*alias)(c)}

	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if aux.SessionStart != nil {
		// Shared with renewal's decoder so the two cannot drift apart; keeping
		// the fraction is what stops a revocation from catching the login that
		// followed it. See timeFromNumericDate.
		c.SessionStart = timeFromNumericDate(*aux.SessionStart)
	}
	return nil
}

// uiStreamPaths are the streaming endpoints the UI opens from the browser.
//
// A credential in a URL is logged by every hop it passes: the server's access
// log, any proxy in front of it, and the browser's own history. These endpoints
// used to accept the session token that way, which is why a copy of a 24-hour
// JWT had to live in localStorage where any XSS could read it.
//
// None of that was necessary. A browser sends the HttpOnly hermod_session
// cookie on a same-origin WebSocket handshake (RFC 6455 §4.1) exactly as it
// does for any other request — which is how the sinks, sources and layout
// status sockets have always authenticated. So the UI sends no token here, and
// these paths refuse one, which is what stops the habit coming back.
//
// /api/ws/in and /api/ws/out are deliberately absent. They are integration
// endpoints with no auth of their own, so an external non-browser client that
// cannot set headers has only the query parameter. Tightening them would be a
// silent break for someone else's running integration; the residual is recorded
// in SECURITY.md.
var uiStreamPaths = map[string]bool{
	"/api/ws/live":           true,
	"/api/ws/status":         true,
	"/api/ws/dashboard":      true,
	"/api/ws/logs":           true,
	"/api/ws/debugger":       true,
	"/api/notifications/sse": true,
}

func isUIStreamPath(path string) bool { return uiStreamPaths[path] }

// extractSessionToken returns the presented token and whether it came from the
// query string.
//
// The caller needs the origin, not just the value: a credential in a URL is
// held to a different standard than one in a header or a cookie, because only
// the URL gets logged by every hop in between.
// authenticatedByCookie reports whether the session came from the cookie rather
// than a header or query parameter. Only that case is a CSRF vector: the
// browser attaches the cookie automatically, whereas a header has to be set
// deliberately by a client that already holds the credential.
func authenticatedByCookie(r *http.Request) bool {
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return false
	}
	if r.Header.Get("X-Worker-Token") != "" {
		return false
	}
	if r.URL.Query().Get("token") != "" {
		return false
	}
	c, err := r.Cookie("hermod_session")
	return err == nil && c.Value != ""
}

func extractSessionToken(r *http.Request) (token string, fromQuery bool, ok bool) {
	authHeader := r.Header.Get("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") {
		return authHeader[7:], false, true
	}

	// Query parameter: the only option for WebSocket and EventSource clients.
	if t := r.URL.Query().Get("token"); t != "" {
		return t, true, true
	}

	cookie, err := r.Cookie("hermod_session")
	if err == nil {
		return cookie.Value, false, true
	}

	return "", false, false
}

func parseSessionClaims(tokenString string, secret []byte) (SessionClaims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &SessionClaims{}, func(token *jwt.Token) (any, error) {
		// Pin the signing algorithm to HMAC to prevent algorithm-confusion attacks
		// (e.g. "none" or RS256 forgery where a public key is treated as an HMAC secret).
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return secret, nil
	}, jwt.WithValidMethods([]string{"HS256"}))

	if err != nil {
		return SessionClaims{}, err
	}

	if claims, ok := token.Claims.(*SessionClaims); ok && token.Valid {
		return *claims, nil
	}

	return SessionClaims{}, errors.New("invalid token")
}

func (h *Handler) RecordAuditLog(r *http.Request, level, message, action string, workflowID, sourceID, sinkID string, data any) {
	ctx := r.Context()
	l := storage.Log{
		Timestamp:  time.Now(),
		Level:      level,
		Message:    message,
		Action:     action,
		WorkflowID: workflowID,
		SourceID:   sourceID,
		SinkID:     sinkID,
	}

	user, _ := ctx.Value(UserContextKey).(*storage.User)
	if user != nil {
		l.UserID = user.ID
		l.Username = user.Username
	}

	var payloadStr string
	if data != nil {
		if str, ok := data.(string); ok {
			payloadStr = string(redactAuditPayload([]byte(str)))
		} else if b, err := json.Marshal(data); err == nil {
			payloadStr = string(redactAuditPayload(b))
		}
		l.Data = payloadStr
	}

	_ = h.LogStorage.CreateLog(ctx, l)

	// Also write to dedicated audit_logs table
	entityType := ""
	entityID := ""
	switch {
	case sourceID == "user" || sourceID == "vhost" || sourceID == "agent":
		entityType = sourceID
		entityID = workflowID
	case workflowID != "":
		entityType = "workflow"
		entityID = workflowID
	case sourceID != "":
		entityType = "source"
		entityID = sourceID
	case sinkID != "":
		entityType = "sink"
		entityID = sinkID
	}

	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if ip == "" {
		ip = r.RemoteAddr
	}

	audit := storage.AuditLog{
		Timestamp:  time.Now(),
		UserID:     l.UserID,
		Username:   l.Username,
		Action:     action,
		EntityType: entityType,
		EntityID:   entityID,
		Payload:    payloadStr,
		IP:         ip,
		VHost:      h.auditVHost(ctx, entityType, entityID, payloadStr),
	}
	_ = h.LogStorage.CreateAuditLog(ctx, audit)
}

func (h *Handler) HtmlEscape(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		"\"", "&quot;",
		"'", "&#39;",
	)
	return r.Replace(s)
}

func (h *Handler) WantsHTML(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

func (h *Handler) IsFirstRun(ctx context.Context) bool {
	// If DB config file is missing, we are definitely in first-run state
	if !config.IsDBConfigured() {
		return true
	}
	// If storage is not initialized but config exists, it's a failed connection, not a first run.
	if h.Storage == nil {
		return false
	}
	// Check if any user exists
	_, total, err := h.Storage.ListUsers(ctx, storage.CommonFilter{Limit: 1})
	if err != nil {
		// If already configured, a DB error should NOT trigger first-run state.
		return false
	}
	return total == 0
}

// hostMatches reports whether the host of the given URL exactly equals the
// allowed host. The allowed value may be a bare host or a full origin URL.
func hostMatches(rawURL, allowed string) bool {
	if rawURL == "" {
		return false
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return false
	}
	allowedHost := allowed
	if strings.Contains(allowed, "://") {
		if au, aerr := url.Parse(allowed); aerr == nil && au.Host != "" {
			allowedHost = au.Host
		}
	}
	return strings.EqualFold(u.Host, allowedHost)
}

func (h *Handler) IsOriginAllowed(origin, referer, allowed string) bool {
	if allowed == "" {
		return true
	}
	allowedList := strings.SplitSeq(allowed, ",")
	for a := range allowedList {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		// Exact host comparison to avoid substring spoofing
		// (e.g. "example.com" matching "evil-example.com.attacker.io").
		if hostMatches(origin, a) || hostMatches(referer, a) {
			return true
		}
	}
	return false
}

func (h *Handler) IsRateLimited(r *http.Request, sourceID string, limit int) bool {
	if limit <= 0 {
		return false
	}

	ip := ClientIP(r)

	key := fmt.Sprintf("%s:%s:%s", sourceID, ip, time.Now().Format("2006-01-02:15"))

	// Atomically increment-and-check to avoid a TOCTOU race under concurrency.
	val, _ := h.FormRateLimit.LoadOrStore(key, new(atomic.Int64))
	counter, ok := val.(*atomic.Int64)
	if !ok {
		// Defensive: should never happen, but never panic on a hot path.
		return false
	}
	if counter.Add(1) > int64(limit) {
		return true
	}

	// Lazy start cleanup
	h.StartRateLimitCleanup()

	return false
}

func (h *Handler) StartRateLimitCleanup() {
	h.RateLimitOnce.Do(func() {
		// Ensure a non-nil quit channel even when the Handler was constructed
		// directly (e.g. in tests) without initializing RateLimitQuit.
		quit := h.RateLimitQuit
		if quit == nil {
			quit = make(chan struct{})
			h.RateLimitQuit = quit
		}
		go h.rateLimitCleanupLoop(quit)
	})
}

// rateLimitCleanupLoop periodically purges stale rate-limit counters until the
// quit channel is closed.
func (h *Handler) rateLimitCleanupLoop(quit <-chan struct{}) {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			h.purgeExpiredRateLimits()
		case <-quit:
			return
		}
	}
}

// purgeExpiredRateLimits removes rate-limit counters whose hourly window is more
// than two hours old.
func (h *Handler) purgeExpiredRateLimits() {
	now := time.Now()

	h.FormRateLimit.Range(func(key, _ any) bool {
		k, ok := key.(string)
		if !ok {
			return true
		}
		// Format: sourceID:IP:YYYY-MM-DD:HH — the last part is the window.
		parts := strings.Split(k, ":")
		if len(parts) < 3 {
			return true
		}
		t, err := time.Parse("2006-01-02:15", parts[len(parts)-1])
		if err == nil && now.Sub(t) > 2*time.Hour {
			h.FormRateLimit.Delete(key)
		}
		return true
	})

	// Also purge stale login attempts to avoid memory leak
	h.LoginAttempts.Range(func(key, value any) bool {
		a, ok := value.(*LoginAttempt)
		if !ok {
			return true
		}
		a.Mu.Lock()
		lastFailure := a.LastFailure
		a.Mu.Unlock()

		if !lastFailure.IsZero() && now.Sub(lastFailure) > LoginAttemptWindow*2 {
			h.LoginAttempts.Delete(key)
		}
		return true
	})
}

// verifyTurnstile validates a Cloudflare Turnstile token using a context-aware
// HTTP client with a bounded timeout. The client port is stripped from the
// remote address before it is sent upstream.
func (h *Handler) verifyTurnstile(r *http.Request, payload map[string]any, secret string) error {
	token, _ := payload["cf-turnstile-response"].(string)
	if token == "" {
		return errors.New("missing bot protection token")
	}

	remoteIP, _, splitErr := net.SplitHostPort(r.RemoteAddr)
	if splitErr != nil {
		remoteIP = r.RemoteAddr
	}

	form := url.Values{
		"secret":   {secret},
		"response": {token},
		"remoteip": {remoteIP},
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, "https://challenges.cloudflare.com/turnstile/v0/siteverify", strings.NewReader(form.Encode()))
	if reqErr != nil {
		return errors.New("failed to verify bot protection")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("failed to verify bot protection")
	}
	defer func() { _ = resp.Body.Close() }()

	var res struct {
		Success bool `json:"success"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil || !res.Success {
		return errors.New("bot detected (turnstile)")
	}
	return nil
}

func (h *Handler) BotProtectionCheck(r *http.Request, payload map[string]any, enable bool, minMs int, srcCfg map[string]string) error {
	ct := r.Header.Get("Content-Type")
	if !enable || (!strings.Contains(ct, "application/x-www-form-urlencoded") && !strings.Contains(ct, "multipart/form-data") && !strings.Contains(ct, "application/json")) {
		return nil
	}

	// Turnstile check if configured
	if srcCfg != nil && srcCfg["turnstile_secret"] != "" {
		if err := h.verifyTurnstile(r, payload, srcCfg["turnstile_secret"]); err != nil {
			return err
		}
	}

	// Honeypot field must be empty
	if hp, ok := payload["website"].(string); ok && strings.TrimSpace(hp) != "" {
		return errors.New("bot detected")
	}

	// Token + minimum submit time window (skip for JSON/API submissions)
	if !strings.Contains(ct, "application/json") {
		return verifyFormTiming(r, payload, minMs)
	}

	return nil
}

func (h *Handler) WakeUpWorkflow(ctx context.Context, resourceType string, path string) bool {
	// 1. Find the source with this path
	sources, _, err := h.Storage.ListSources(ctx, storage.CommonFilter{})
	if err != nil {
		return false
	}

	var sourceID string
	for _, src := range sources {
		if src.Type == resourceType && src.Config["path"] == path {
			sourceID = src.ID
			break
		}
	}

	if sourceID == "" {
		return false
	}

	// 2. Find workflows using this source
	workflows, _, err := h.Storage.ListWorkflows(ctx, storage.CommonFilter{})
	if err != nil {
		return false
	}

	wokeUp := false
	for _, wf := range workflows {
		if wf.Status != "Parked" {
			continue
		}

		for _, node := range wf.Nodes {
			if node.Type == "source" && node.RefID == sourceID {
				// Wake it up!
				wf.Status = ""
				_ = h.Storage.UpdateWorkflow(ctx, wf)
				wokeUp = true

				// Start it immediately in the local registry to minimize latency
				if h.Registry != nil {
					_ = h.Registry.StartWorkflow(wf.ID, wf)
				}
			}
		}
	}
	return wokeUp
}

const (
	// maxUploadBytes caps the size of an uploaded file (10 MB).
	maxUploadBytes = 10 << 20
)

// allowedUploadExtensions is an allow-list of file extensions accepted by the
// upload endpoint. Anything not listed here is rejected to avoid storing
// executables, scripts, or other dangerous content.
var allowedUploadExtensions = map[string]struct{}{
	".csv":     {},
	".tsv":     {},
	".json":    {},
	".jsonl":   {},
	".ndjson":  {},
	".xml":     {},
	".yaml":    {},
	".yml":     {},
	".txt":     {},
	".parquet": {},
	".avro":    {},
	".xlsx":    {},
	".png":     {},
	".jpg":     {},
	".jpeg":    {},
	".svg":     {},
	".gif":     {},
	".pem":     {},
	".crt":     {},
	".key":     {},
	".sql":     {},
	".gz":      {},
	".zip":     {},
}

// uploadFile handles multipart file uploads, sanitizes the filename, and
// stores the file using the configured file storage, returning the path or URI.
func (h *Handler) UploadFile(w http.ResponseWriter, r *http.Request) {
	if h.FileStorage == nil {
		http.Error(w, "File storage not initialized", http.StatusInternalServerError)
		return
	}

	// Enforce the size limit at the body level so oversized uploads are rejected
	// before being buffered to memory/disk.
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		http.Error(w, "Failed to parse form (file too large or malformed)", http.StatusBadRequest)
		return
	}

	file, handler, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "Failed to get file", http.StatusBadRequest)
		return
	}
	defer file.Close()

	// Sanitize filename and prevent path traversal/overwrites.
	name := filepath.Base(handler.Filename)
	name = strings.ReplaceAll(name, "..", "_")

	// Enforce the extension allow-list.
	ext := strings.ToLower(filepath.Ext(name))
	if _, ok := allowedUploadExtensions[ext]; !ok {
		http.Error(w, "Unsupported file type", http.StatusUnsupportedMediaType)
		return
	}

	if name == "" || name == ext {
		name = fmt.Sprintf("upload-%d%s", time.Now().UnixNano(), ext)
	} else {
		// Add timestamp to ensure uniqueness.
		base := strings.TrimSuffix(name, filepath.Ext(name))
		name = fmt.Sprintf("%s-%d%s", base, time.Now().UnixNano(), ext)
	}

	path, err := h.FileStorage.Save(r.Context(), name, file)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to save file: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"path": path,
	})
}

var (
	// ipv4Re matches IPv4 addresses (optionally followed by :port).
	ipv4Re = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}(?::\d{1,5})?\b`)
	// ipv6Re matches bracketed IPv6 host:port forms like [::1]:5432.
	ipv6Re = regexp.MustCompile(`\[[0-9A-Fa-f:]+\](?::\d{1,5})?`)
	// hostPortRe matches hostname:port pairs (e.g. db.internal:5432).
	hostPortRe = regexp.MustCompile(`\b[A-Za-z0-9][A-Za-z0-9.\-]*:\d{2,5}\b`)
)

// SanitizeDBError strips network identifiers (IP addresses, hostnames and
// ports) from a database connection error so they are never exposed to clients.
func SanitizeDBError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	msg = ipv6Re.ReplaceAllString(msg, "[redacted]")
	msg = ipv4Re.ReplaceAllString(msg, "[redacted]")
	msg = hostPortRe.ReplaceAllString(msg, "[redacted]")
	return msg
}

// MarkWorkerDraining records that a graceful shutdown has been requested for the
// verifyFormTiming validates the anti-bot form token and the minimum submit
// time window for browser (non-JSON) form submissions.
func verifyFormTiming(r *http.Request, payload map[string]any, minMs int) error {
	tokenCookie, _ := r.Cookie("hf_token")
	formToken, _ := payload["hf_token"].(string)
	if tokenCookie != nil && (formToken == "" || tokenCookie.Value != formToken) {
		return errors.New("invalid form token")
	}

	issuedCookie, _ := r.Cookie("hf_issued")
	if issuedCookie == nil || issuedCookie.Value == "" || minMs <= 0 {
		return nil
	}
	ms, convErr := strconv.ParseInt(issuedCookie.Value, 10, 64)
	if convErr != nil {
		return nil
	}
	if time.Since(time.UnixMilli(ms)).Milliseconds() < int64(minMs) {
		return errors.New("submitted too quickly")
	}
	return nil
}

// SetWorker installs the worker. Safe to call while the server is serving: on a
// first run the worker does not exist until setup provides a database, and that
// happens on a request goroutine.
func (h *Handler) SetWorker(w WorkerUpdater) {
	h.workerMu.Lock()
	defer h.workerMu.Unlock()
	h.Worker = w
}

// CurrentWorker returns the worker, or nil if none is running. Read through
// this rather than the field: it can be installed after startup.
func (h *Handler) CurrentWorker() WorkerUpdater {
	h.workerMu.RLock()
	defer h.workerMu.RUnlock()
	return h.Worker
}
