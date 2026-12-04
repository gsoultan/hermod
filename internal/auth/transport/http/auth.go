// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package http

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/gsoultan/gsmail"
	"github.com/gsoultan/gsmail/smtp"
	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/config"
	"github.com/gsoultan/hermod/internal/notification"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/oauth2"
)

func (h *AuthHandler) RegisterAuthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/login", h.Login)
	mux.HandleFunc("POST /api/auth/2fa/login", h.Login2FA)
	mux.HandleFunc("POST /api/auth/2fa/setup", h.Setup2FA)
	mux.HandleFunc("POST /api/auth/2fa/verify", h.Verify2FA)
	// Pre-auth (pending-token) enrollment endpoints to allow 2FA registration during login
	mux.HandleFunc("POST /api/auth/2fa/setup/pending", h.Setup2FAPending)
	mux.HandleFunc("POST /api/auth/2fa/verify/pending", h.Verify2FAPending)
	mux.HandleFunc("POST /api/auth/2fa/disable", h.Disable2FA)
	mux.HandleFunc("POST /api/auth/generate-password", h.GeneratePasswordHandler)
	mux.HandleFunc("GET /api/auth/oidc", h.OidcLogin)
	mux.HandleFunc("GET /api/auth/callback", h.OidcCallback)
	mux.HandleFunc("POST /api/forgot-password", h.ForgotPassword)
	mux.HandleFunc("POST /api/logout", h.Logout)
	mux.HandleFunc("GET /api/me", h.Me)
	mux.HandleFunc("PUT /api/me", h.UpdateMe)
	mux.Handle("GET /api/users", h.AdminOnly(h.ListUsers))
	mux.Handle("GET /api/users/{id}", h.AdminOnly(h.GetUser))
	mux.Handle("POST /api/users", h.AdminOnly(h.CreateUser))
	mux.Handle("PUT /api/users/{id}", h.AdminOnly(h.UpdateUser))
	mux.HandleFunc("PUT /api/users/{id}/password", h.ChangeUserPassword)
	mux.Handle("DELETE /api/users/{id}", h.AdminOnly(h.DeleteUser))
	mux.HandleFunc("GET /api/vhosts", h.ListVHosts)
	mux.HandleFunc("GET /api/vhosts/", h.ListVHosts)
	mux.HandleFunc("GET /api/vhosts/{id}", h.GetVHost)
	mux.Handle("POST /api/vhosts", h.AdminOnly(h.CreateVHost))
	mux.Handle("POST /api/vhosts/", h.AdminOnly(h.CreateVHost))
	mux.Handle("PUT /api/vhosts/{id}", h.AdminOnly(h.UpdateVHost))
	mux.Handle("DELETE /api/vhosts/{id}", h.AdminOnly(h.DeleteVHost))

	// A vhost's secrets. EditorOnly is the role floor; each handler also checks
	// that the caller has the vhost. The worker route is the only one that
	// returns a value, and it answers a worker's token only.
	mux.Handle("GET /api/vhosts/{vhost}/retention", h.EditorOnly(h.GetVHostRetention))
	mux.Handle("PUT /api/vhosts/{vhost}/retention", h.AdminOnly(h.PutVHostRetention))
	mux.Handle("GET /api/vhosts/{vhost}/secrets", h.EditorOnly(h.ListVHostSecrets))
	mux.Handle("PUT /api/vhosts/{vhost}/secrets/{name}", h.EditorOnly(h.PutVHostSecret))
	mux.Handle("DELETE /api/vhosts/{vhost}/secrets/{name}", h.EditorOnly(h.DeleteVHostSecret))
	mux.HandleFunc("GET /api/worker/vhosts/{vhost}/secrets/{name}", h.GetVHostSecretForWorker)
}

// sessionCookie delegates to the shared builder in handlers, so login, 2FA,
// renewal and logout cannot drift apart on the attributes that decide whether a
// browser treats two cookies as the same one.
func sessionCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return handlers.SessionCookie(r, value, maxAge)
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var creds struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&creds); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Enforce account lockout after too many failed attempts.
	attemptKey := loginAttemptKey(creds.Username, r)
	if locked, retryAfter := h.CheckLoginLockout(attemptKey); locked {
		h.RecordAuditLog(r, "WARN", "Login blocked for "+creds.Username+" (too many failed attempts)", "login", "", "user", "", nil)
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())+1))
		h.JsonError(w, "too many failed login attempts, please try again later", http.StatusTooManyRequests)
		return
	}

	user, err := h.Storage.GetUserByUsername(r.Context(), creds.Username)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			h.RegisterFailedLogin(attemptKey)
			h.JsonError(w, "invalid username or password", http.StatusUnauthorized)
		} else {
			// Never expose raw database errors (which can leak host/IP and port).
			h.JsonError(w, "internal server error", http.StatusInternalServerError)
		}
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(creds.Password)); err != nil {
		h.RegisterFailedLogin(attemptKey)
		h.JsonError(w, "invalid username or password", http.StatusUnauthorized)
		return
	}

	// Successful credential check: clear any failed-attempt state.
	h.ResetLoginAttempts(attemptKey)

	dbCfg, err := config.LoadDBConfig()
	if err != nil {
		h.JsonError(w, "failed to load config", http.StatusInternalServerError)
		return
	}
	if strings.TrimSpace(dbCfg.JWTSecret) == "" {
		// Refuse to sign tokens with an empty secret (would make them trivially forgeable).
		h.JsonError(w, "server is misconfigured: missing JWT secret", http.StatusInternalServerError)
		return
	}

	if user.TwoFactorEnabled {
		// If 2FA is marked enabled but no secret is stored, the user must enroll now.
		// This can happen if an admin toggled the flag without completing verification.
		if strings.TrimSpace(user.TwoFactorSecret) == "" {
			pendingToken := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
				"id":       user.ID,
				"username": user.Username,
				"pending":  true,
				"exp":      time.Now().Add(time.Minute * 5).Unix(),
			})
			pendingTokenString, err := pendingToken.SignedString([]byte(dbCfg.JWTSecret))
			if err != nil {
				h.JsonError(w, "failed to generate pending token", http.StatusInternalServerError)
				return
			}

			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"two_factor_enroll_required": true,
				"user_id":                    user.ID,
				"pending_token":              pendingTokenString,
			})
			return
		}
		pendingToken := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"id":       user.ID,
			"username": user.Username,
			"pending":  true,
			"exp":      time.Now().Add(time.Minute * 5).Unix(),
		})
		pendingTokenString, err := pendingToken.SignedString([]byte(dbCfg.JWTSecret))
		if err != nil {
			h.JsonError(w, "failed to generate pending token", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"two_factor_required": true,
			"user_id":             user.ID,
			"pending_token":       pendingTokenString,
		})
		return
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256,
		handlers.NewSessionClaims(user.ID, user.Username, string(user.Role), user.VHosts))

	tokenString, err := token.SignedString([]byte(dbCfg.JWTSecret))
	if err != nil {
		h.JsonError(w, "failed to generate token", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, sessionCookie(r, tokenString, handlers.SessionCookieMaxAge()))
	// A session and its CSRF token begin together: the token is only meaningful
	// while there is a cookie-authenticated session to protect.
	handlers.IssueCSRFToken(w, r)
	h.RecordAuditLog(r, "INFO", "User "+user.Username+" logged in", "login", user.ID, "user", "", nil)

	// The session token is NOT returned in the body.
	//
	// It used to be, and the UI stored that copy in localStorage so it could
	// read the role out of the claims and put the token in WebSocket URLs.
	// Both needs are gone -- the role comes from GET /api/me and streams
	// authenticate with the cookie -- so returning it would only recreate a
	// credential that JavaScript can reach and an XSS can take.
	//
	// The cookie set above is the whole session.
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

var (
	oidcProviderCache   = map[string]*oidc.Provider{}
	oidcProviderCacheMu sync.RWMutex
)

// oidcProvider returns a cached OIDC provider for the configured issuer,
// avoiding a discovery round-trip on every login/callback request.
func oidcProvider(ctx context.Context, issuer string) (*oidc.Provider, error) {
	oidcProviderCacheMu.RLock()
	p, ok := oidcProviderCache[issuer]
	oidcProviderCacheMu.RUnlock()
	if ok {
		return p, nil
	}
	p, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, err
	}
	oidcProviderCacheMu.Lock()
	oidcProviderCache[issuer] = p
	oidcProviderCacheMu.Unlock()
	return p, nil
}

// requestIsHTTPS reports whether the request was served over TLS, honoring a
// trusted X-Forwarded-Proto header set by a reverse proxy.
func requestIsHTTPS(r *http.Request) bool {
	if strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		return true
	}
	return r.TLS != nil
}

func (h *AuthHandler) OidcLogin(w http.ResponseWriter, r *http.Request) {
	if h.Config == nil || !h.Config.Auth.OIDC.Enabled {
		h.JsonError(w, "OIDC is not enabled", http.StatusForbidden)
		return
	}

	ctx := r.Context()
	provider, err := oidcProvider(ctx, h.Config.Auth.OIDC.IssuerURL)
	if err != nil {
		h.JsonError(w, "Failed to get provider: "+err.Error(), http.StatusInternalServerError)
		return
	}

	scopes := h.Config.Auth.OIDC.Scopes
	if len(scopes) == 0 {
		scopes = []string{oidc.ScopeOpenID, "profile", "email"}
	}

	oauth2Config := oauth2.Config{
		ClientID:     h.Config.Auth.OIDC.ClientID,
		ClientSecret: h.Config.Auth.OIDC.ClientSecret,
		RedirectURL:  h.Config.Auth.OIDC.RedirectURL,
		Endpoint:     provider.Endpoint(),
		Scopes:       scopes,
	}

	state, _ := h.GenerateRandomPassword(16)
	http.SetCookie(w, &http.Cookie{
		Name:     "oidc_state",
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		Secure:   requestIsHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   300,
	})

	http.Redirect(w, r, oauth2Config.AuthCodeURL(state), http.StatusFound)
}

func (h *AuthHandler) OidcCallback(w http.ResponseWriter, r *http.Request) {
	if h.Config == nil || !h.Config.Auth.OIDC.Enabled {
		h.JsonError(w, "OIDC is not enabled", http.StatusForbidden)
		return
	}

	ctx := r.Context()
	stateCookie, err := r.Cookie("oidc_state")
	if err != nil || r.URL.Query().Get("state") != stateCookie.Value {
		h.JsonError(w, "Invalid state", http.StatusBadRequest)
		return
	}

	provider, err := oidcProvider(ctx, h.Config.Auth.OIDC.IssuerURL)
	if err != nil {
		h.JsonError(w, "Failed to get provider: "+err.Error(), http.StatusInternalServerError)
		return
	}

	oauth2Config := oauth2.Config{
		ClientID:     h.Config.Auth.OIDC.ClientID,
		ClientSecret: h.Config.Auth.OIDC.ClientSecret,
		RedirectURL:  h.Config.Auth.OIDC.RedirectURL,
		Endpoint:     provider.Endpoint(),
	}

	oauth2Token, err := oauth2Config.Exchange(ctx, r.URL.Query().Get("code"))
	if err != nil {
		h.JsonError(w, "Failed to exchange token", http.StatusInternalServerError)
		return
	}

	rawIDToken, ok := oauth2Token.Extra("id_token").(string)
	if !ok {
		h.JsonError(w, "No id_token", http.StatusInternalServerError)
		return
	}

	verifier := provider.Verifier(&oidc.Config{ClientID: h.Config.Auth.OIDC.ClientID})
	idToken, err := verifier.Verify(ctx, rawIDToken)
	if err != nil {
		h.JsonError(w, "Failed to verify ID token", http.StatusInternalServerError)
		return
	}

	var claims struct {
		Email    string `json:"email"`
		Username string `json:"preferred_username"`
		Name     string `json:"name"`
	}
	if err := idToken.Claims(&claims); err != nil {
		h.JsonError(w, "Failed to parse claims", http.StatusInternalServerError)
		return
	}

	// Find or create user
	var user storage.User
	var uErr error
	user, uErr = h.Storage.GetUserByEmail(ctx, claims.Email)
	if uErr != nil {
		// Auto-provision user
		user = storage.User{
			ID:       uuid.New().String(),
			Username: claims.Username,
			FullName: claims.Name,
			Email:    claims.Email,
			Role:     storage.RoleViewer, // Default role
		}
		if user.Username == "" {
			user.Username = claims.Email
		}
		_ = h.Storage.CreateUser(ctx, user)
	}

	// Generate Hermod JWT and set cookie
	dbCfg, err := config.LoadDBConfig()
	if err != nil {
		h.JsonError(w, "failed to load config", http.StatusInternalServerError)
		return
	}

	claimsMap := jwt.MapClaims{
		"id":       user.ID,
		"username": user.Username,
		"role":     string(user.Role),
		"exp":      time.Now().Add(time.Hour * 24).Unix(),
	}
	if len(user.VHosts) > 0 {
		claimsMap["vhosts"] = user.VHosts
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claimsMap)
	tokenString, err := token.SignedString([]byte(dbCfg.JWTSecret))
	if err != nil {
		h.JsonError(w, "failed to generate token", http.StatusInternalServerError)
		return
	}

	h.RecordAuditLog(r, "INFO", "User "+user.Username+" logged in (OIDC)", "login", user.ID, "user", "", nil)

	http.SetCookie(w, sessionCookie(r, tokenString, handlers.SessionCookieMaxAge()))
	// A session and its CSRF token begin together: the token is only meaningful
	// while there is a cookie-authenticated session to protect.
	handlers.IssueCSRFToken(w, r)

	http.Redirect(w, r, "/", http.StatusFound)
}

func (h *AuthHandler) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	user, err := h.Storage.GetUserByEmail(r.Context(), req.Email)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]string{"message": "If the email exists, a new password has been sent."})
			return
		}
		h.JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	newPass, _ := h.GenerateRandomPassword(12)
	hashedPass, _ := bcrypt.GenerateFromPassword([]byte(newPass), bcrypt.DefaultCost)
	user.Password = string(hashedPass)
	_ = h.Storage.UpdateUser(r.Context(), user)

	h.RecordAuditLog(r, "INFO", "Password reset for "+user.Username, "update", user.ID, "user", "", nil)

	val, err := h.Storage.GetSetting(r.Context(), "notification_settings")
	if err != nil || val == "" {
		h.JsonError(w, "SMTP is not configured", http.StatusInternalServerError)
		return
	}

	var ns notification.NotificationSettings
	_ = json.Unmarshal([]byte(val), &ns)

	sender := smtp.NewSender(ns.SMTPHost, ns.SMTPPort, ns.SMTPUser, ns.SMTPPassword, ns.SMTPSSL)
	emailBody := "Your new password is: " + newPass
	email := gsmail.Email{
		From:    ns.SMTPFrom,
		To:      []string{user.Email},
		Subject: "Hermod Password Reset",
		Body:    []byte(emailBody),
	}
	_ = sender.Send(r.Context(), email)

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": "A new password has been sent to your email."})
}

func (h *AuthHandler) GenerateRandomPassword(length int) (string, error) {
	b := make([]byte, length)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	for i := range b {
		b[i] = charset[int(b[i])%len(charset)]
	}
	return string(b), nil
}

func (h *AuthHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	role, _ := h.GetRoleAndVHosts(r)
	if role != storage.RoleAdministrator {
		h.JsonError(w, "Forbidden", http.StatusForbidden)
		return
	}

	users, total, err := h.Storage.ListUsers(r.Context(), h.ParseCommonFilter(r))
	if err != nil {
		h.JsonError(w, "Failed to list users", http.StatusInternalServerError)
		return
	}

	for i := range users {
		h.SanitizeUser(&users[i])
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"data":  users,
		"total": total,
	})
}

func (h *AuthHandler) GetUser(w http.ResponseWriter, r *http.Request) {
	role, _ := h.GetRoleAndVHosts(r)
	if role != storage.RoleAdministrator {
		h.JsonError(w, "Forbidden", http.StatusForbidden)
		return
	}

	id := r.PathValue("id")
	user, err := h.Storage.GetUser(r.Context(), id)
	if err != nil {
		h.JsonError(w, "User not found", http.StatusNotFound)
		return
	}
	h.SanitizeUser(&user)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(user)
}

func (h *AuthHandler) CreateUser(w http.ResponseWriter, r *http.Request) {
	// Allow creating the very first user during initial setup without authentication.
	// If users already exist, only administrators can create new users.
	initialSetup := false
	if h.Storage != nil {
		if _, total, err := h.Storage.ListUsers(r.Context(), storage.CommonFilter{Limit: 1}); err == nil && total == 0 {
			initialSetup = true
		}
	}

	if !initialSetup {
		role, _ := h.GetRoleAndVHosts(r)
		if role != storage.RoleAdministrator {
			h.JsonError(w, "Forbidden", http.StatusForbidden)
			return
		}
	}

	var user storage.User
	if err := json.NewDecoder(r.Body).Decode(&user); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	if h.usernameTaken(r.Context(), user.Username, "") {
		h.JsonError(w, "Another user is already named "+user.Username, http.StatusConflict)
		return
	}

	if user.Password != "" {
		hashed, _ := bcrypt.GenerateFromPassword([]byte(user.Password), bcrypt.DefaultCost)
		user.Password = string(hashed)
	}

	if user.ID == "" {
		user.ID = uuid.New().String()
	}

	// Ensure the first user is an administrator if not specified
	if initialSetup && user.Role == "" {
		user.Role = storage.RoleAdministrator
	}
	// Anyone after the first starts with the least a role can do.
	if user.Role == "" {
		user.Role = storage.RoleViewer
	}
	if !user.Role.Valid() {
		h.JsonError(w, unknownRoleMessage(user.Role), http.StatusBadRequest)
		return
	}

	if err := h.Storage.CreateUser(r.Context(), user); err != nil {
		h.JsonError(w, "Failed to create user: "+err.Error(), http.StatusInternalServerError)
		return
	}

	h.SanitizeUser(&user)
	h.RecordAuditLog(r, "INFO", "Created user "+user.Username, "create", user.ID, "user", "", user)

	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(user)
}

// revokeSessionsOf ends every session a user holds, because something changed
// that their token can no longer be trusted to reflect.
//
// The auth middleware builds the request's user from the token's claims and
// never reads the database — that is what keeps an authenticated request free of
// I/O — so those claims stay authoritative until the token expires. Every
// administrative action that invalidates them has to say so here, or it does not
// take effect until the session happens to end.
//
// Replication failure is logged, not returned: the revocation still holds on
// this instance, and failing the administrative action the operator just
// performed is the worse outcome.
func (h *AuthHandler) revokeSessionsOf(r *http.Request, userID, action, reason string) {
	if userID == "" {
		return
	}
	if err := h.SessionRevoker().RevokeUser(r.Context(), userID); err != nil {
		h.RecordAuditLog(r, "WARN", reason+", but session revocation did not replicate: "+err.Error(),
			action, userID, "user", "", nil)
		return
	}
	h.RecordAuditLog(r, "INFO", reason+"; all sessions revoked", action, userID, "user", "", nil)
}

// sameVHosts compares two vhost grants as sets.
//
// Order is not meaning here, and a UI that re-sends the same grants in a
// different order must not look like a permission change — that would log people
// out for saving a form they did not alter.
func sameVHosts(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

// unknownRoleMessage says which roles there are. A role the guard does not
// know is allowed nothing, so saving one would lock the user out of
// everything while looking like it worked.
func unknownRoleMessage(role storage.Role) string {
	return "Unknown role " + strconv.Quote(string(role)) + ": choose Administrator, Editor, Operator or Viewer"
}

func (h *AuthHandler) UpdateUser(w http.ResponseWriter, r *http.Request) {
	role, _ := h.GetRoleAndVHosts(r)
	if role != storage.RoleAdministrator {
		h.JsonError(w, "Forbidden", http.StatusForbidden)
		return
	}

	id := r.PathValue("id")
	var req storage.User
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	user, err := h.Storage.GetUser(r.Context(), id)
	if err != nil {
		h.JsonError(w, "User not found", http.StatusNotFound)
		return
	}

	// Kept to compare against after the merge: only some of these fields are
	// carried in a session's claims, and only those need to end sessions.
	before := user

	// Merge changes
	if req.Username != "" {
		if req.Username != user.Username && h.usernameTaken(r.Context(), req.Username, user.ID) {
			h.JsonError(w, "Another user is already named "+req.Username, http.StatusConflict)
			return
		}
		user.Username = req.Username
	}
	if req.FullName != "" {
		user.FullName = req.FullName
	}
	if req.Email != "" {
		user.Email = req.Email
	}
	if req.Role != "" {
		if !req.Role.Valid() {
			h.JsonError(w, unknownRoleMessage(req.Role), http.StatusBadRequest)
			return
		}
		user.Role = req.Role
	}
	if req.VHosts != nil {
		user.VHosts = req.VHosts
	}
	user.TwoFactorEnabled = req.TwoFactorEnabled
	if req.TwoFactorSecret != "" {
		user.TwoFactorSecret = req.TwoFactorSecret
	}

	if req.Password != "" {
		hashed, _ := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
		user.Password = string(hashed)
	}

	if err := h.Storage.UpdateUser(r.Context(), user); err != nil {
		h.JsonError(w, "Failed to update user: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Revoke only when the change is one a live session would otherwise carry
	// stale: the role and vhosts it authorises with, or the password it was
	// obtained with. A new display name or email changes nothing a request is
	// allowed to do, and logging people out for those would make routine edits
	// an outage — which is how a security control ends up switched off.
	switch {
	case req.Password != "":
		h.revokeSessionsOf(r, user.ID, "update", "Password changed for "+user.Username)
	case before.Role != user.Role:
		h.revokeSessionsOf(r, user.ID, "update",
			"Role changed for "+user.Username+" from "+string(before.Role)+" to "+string(user.Role))
	case !sameVHosts(before.VHosts, user.VHosts):
		h.revokeSessionsOf(r, user.ID, "update", "VHost access changed for "+user.Username)
	}

	h.SanitizeUser(&user)
	h.RecordAuditLog(r, "INFO", "Updated user "+user.Username, "update", user.ID, "user", "", user)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(user)
}

func (h *AuthHandler) ChangeUserPassword(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	// RBAC: only admins or the user themselves can change password
	userCtx, ok := r.Context().Value(handlers.UserContextKey).(*storage.User)
	if ok && userCtx.Role != storage.RoleAdministrator && userCtx.ID != id {
		h.JsonError(w, "Forbidden", http.StatusForbidden)
		return
	}

	var req struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	hashed, _ := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	user, err := h.Storage.GetUser(r.Context(), id)
	if err != nil {
		h.JsonError(w, "User not found", http.StatusNotFound)
		return
	}
	user.Password = string(hashed)

	if err := h.Storage.UpdateUser(r.Context(), user); err != nil {
		h.JsonError(w, "Failed to update password: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// End every session this user holds. A password is changed either because
	// it was rotated or because it was compromised, and in the second case the
	// sessions opened with the old one are exactly what needs to stop working.
	// Leaving them alive makes the change cosmetic against the threat it exists
	// for.
	h.revokeSessionsOf(r, id, "update", "Password changed for "+user.Username)

	// A new password is how an administrator lets a locked-out user back in, so
	// it lifts the lockout too. Without this the user waits out the full
	// lockout with the new password in hand, or the server has to be restarted.
	if n := h.ClearLoginLockout(user.Username); n > 0 {
		h.RecordAuditLog(r, "INFO", "Login lockout cleared for "+user.Username+" after password change", "update", id, "user", "", nil)
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "password updated"})
}

func (h *AuthHandler) DeleteUser(w http.ResponseWriter, r *http.Request) {
	role, _ := h.GetRoleAndVHosts(r)
	if role != storage.RoleAdministrator {
		h.JsonError(w, "Forbidden", http.StatusForbidden)
		return
	}

	id := r.PathValue("id")
	if err := h.Storage.DeleteUser(r.Context(), id); err != nil {
		h.JsonError(w, "Failed to delete user", http.StatusInternalServerError)
		return
	}
	// The account is gone, but its token still authenticates: the middleware
	// builds the request's user from claims and never checks the account still
	// exists. Without this, a deleted user keeps their access for the full life
	// of the token.
	h.revokeSessionsOf(r, id, "delete", "Deleted user "+id)

	h.RecordAuditLog(r, "INFO", "Deleted user "+id, "delete", id, "user", "", nil)
	w.WriteHeader(http.StatusNoContent)
}

func (h *AuthHandler) Setup2FA(w http.ResponseWriter, r *http.Request) {
	userCtx, ok := r.Context().Value(handlers.UserContextKey).(*storage.User)
	if !ok {
		h.JsonError(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	user, err := h.Storage.GetUser(r.Context(), userCtx.ID)
	if err != nil {
		h.JsonError(w, "User not found", http.StatusNotFound)
		return
	}

	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      "Hermod",
		AccountName: user.Email,
	})
	if err != nil {
		h.JsonError(w, "Failed to generate 2FA key", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"secret": key.Secret(),
		"url":    key.URL(),
	})
}

func (h *AuthHandler) Verify2FA(w http.ResponseWriter, r *http.Request) {
	userCtx, ok := r.Context().Value(handlers.UserContextKey).(*storage.User)
	if !ok {
		h.JsonError(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	var req struct {
		Secret string `json:"secret"`
		Code   string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	valid := totp.Validate(req.Code, req.Secret)
	if !valid {
		h.JsonError(w, "Invalid verification code", http.StatusBadRequest)
		return
	}

	user, err := h.Storage.GetUser(r.Context(), userCtx.ID)
	if err != nil {
		h.JsonError(w, "User not found", http.StatusNotFound)
		return
	}

	user.TwoFactorEnabled = true
	user.TwoFactorSecret = req.Secret
	if err := h.Storage.UpdateUser(r.Context(), user); err != nil {
		h.JsonError(w, "Failed to update user", http.StatusInternalServerError)
		return
	}

	h.RecordAuditLog(r, "INFO", "Enabled 2FA for "+user.Username, "update", user.ID, "user", "", nil)
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "2FA enabled"})
}

// Setup2FAPending starts 2FA enrollment using a pending login token (no session required).
// Request body: { "user_id": "...", "pending_token": "..." }
// Response: { "secret": "...", "url": "otpauth://..." }
func (h *AuthHandler) Setup2FAPending(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID       string `json:"user_id"`
		PendingToken string `json:"pending_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	dbCfg, err := config.LoadDBConfig()
	if err != nil {
		h.JsonError(w, "Failed to load config", http.StatusInternalServerError)
		return
	}

	// Verify pending token
	token, err := jwt.Parse(req.PendingToken, func(token *jwt.Token) (any, error) {
		return []byte(dbCfg.JWTSecret), nil
	})
	if err != nil || !token.Valid {
		h.JsonError(w, "Invalid or expired session", http.StatusUnauthorized)
		return
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok || claims["id"] != req.UserID || claims["pending"] != true {
		h.JsonError(w, "Invalid session", http.StatusUnauthorized)
		return
	}

	user, err := h.Storage.GetUser(r.Context(), req.UserID)
	if err != nil {
		h.JsonError(w, "User not found", http.StatusUnauthorized)
		return
	}

	// Only meaningful if 2FA is required but not yet registered.
	if !user.TwoFactorEnabled || strings.TrimSpace(user.TwoFactorSecret) != "" {
		h.JsonError(w, "2FA enrollment not required", http.StatusBadRequest)
		return
	}

	key, err := totp.Generate(totp.GenerateOpts{Issuer: "Hermod", AccountName: user.Email})
	if err != nil {
		h.JsonError(w, "Failed to generate 2FA key", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"secret": key.Secret(),
		"url":    key.URL(),
	})
}

// Verify2FAPending finalizes 2FA enrollment using a pending token and immediately completes login.
// Request body: { "user_id": "...", "pending_token": "...", "secret": "...", "code": "123456" }
// Response: { "token": "..." } (also sets session cookie)
func (h *AuthHandler) Verify2FAPending(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID       string `json:"user_id"`
		PendingToken string `json:"pending_token"`
		Secret       string `json:"secret"`
		Code         string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	if strings.TrimSpace(req.Secret) == "" || strings.TrimSpace(req.Code) == "" {
		h.JsonError(w, "secret and code are required", http.StatusBadRequest)
		return
	}

	dbCfg, err := config.LoadDBConfig()
	if err != nil {
		h.JsonError(w, "Failed to load config", http.StatusInternalServerError)
		return
	}

	// Verify pending token
	token, err := jwt.Parse(req.PendingToken, func(token *jwt.Token) (any, error) {
		return []byte(dbCfg.JWTSecret), nil
	})
	if err != nil || !token.Valid {
		h.JsonError(w, "Invalid or expired session", http.StatusUnauthorized)
		return
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok || claims["id"] != req.UserID || claims["pending"] != true {
		h.JsonError(w, "Invalid session", http.StatusUnauthorized)
		return
	}

	user, err := h.Storage.GetUser(r.Context(), req.UserID)
	if err != nil {
		h.JsonError(w, "User not found", http.StatusUnauthorized)
		return
	}

	// Must be in enrollment-required state
	if !user.TwoFactorEnabled || strings.TrimSpace(user.TwoFactorSecret) != "" {
		h.JsonError(w, "2FA enrollment not required", http.StatusBadRequest)
		return
	}

	// Validate code against provided secret
	if !totp.Validate(req.Code, req.Secret) {
		h.JsonError(w, "Invalid verification code", http.StatusUnauthorized)
		return
	}

	// Persist secret and enable 2FA
	user.TwoFactorSecret = req.Secret
	// TwoFactorEnabled is already true; keep as-is.
	if err := h.Storage.UpdateUser(r.Context(), user); err != nil {
		h.JsonError(w, "Failed to update user", http.StatusInternalServerError)
		return
	}

	// Issue final JWT and set cookie (completes login)
	finalToken := jwt.NewWithClaims(jwt.SigningMethodHS256,
		handlers.NewSessionClaims(user.ID, user.Username, string(user.Role), user.VHosts))
	tokenString, err := finalToken.SignedString([]byte(dbCfg.JWTSecret))
	if err != nil {
		h.JsonError(w, "Failed to generate token", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, sessionCookie(r, tokenString, handlers.SessionCookieMaxAge()))
	// A session and its CSRF token begin together: the token is only meaningful
	// while there is a cookie-authenticated session to protect.
	handlers.IssueCSRFToken(w, r)
	h.RecordAuditLog(r, "INFO", "Enabled 2FA (during login) for "+user.Username, "update", user.ID, "user", "", nil)

	w.Header().Set("Content-Type", "application/json")
	// Session token deliberately not returned; see the note in Login.
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (h *AuthHandler) Disable2FA(w http.ResponseWriter, r *http.Request) {
	userCtx, ok := r.Context().Value(handlers.UserContextKey).(*storage.User)
	if !ok {
		h.JsonError(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	user, err := h.Storage.GetUser(r.Context(), userCtx.ID)
	if err != nil {
		h.JsonError(w, "User not found", http.StatusNotFound)
		return
	}

	user.TwoFactorEnabled = false
	user.TwoFactorSecret = ""
	if err := h.Storage.UpdateUser(r.Context(), user); err != nil {
		h.JsonError(w, "Failed to update user", http.StatusInternalServerError)
		return
	}

	h.RecordAuditLog(r, "INFO", "Disabled 2FA for "+user.Username, "update", user.ID, "user", "", nil)
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "2FA disabled"})
}

func (h *AuthHandler) Login2FA(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID       string `json:"user_id"`
		PendingToken string `json:"pending_token"`
		Code         string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	dbCfg, err := config.LoadDBConfig()
	if err != nil {
		h.JsonError(w, "Failed to load config", http.StatusInternalServerError)
		return
	}

	// Verify pending token
	token, err := jwt.Parse(req.PendingToken, func(token *jwt.Token) (any, error) {
		return []byte(dbCfg.JWTSecret), nil
	})
	if err != nil || !token.Valid {
		h.JsonError(w, "Invalid or expired session", http.StatusUnauthorized)
		return
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok || claims["id"] != req.UserID || claims["pending"] != true {
		h.JsonError(w, "Invalid session", http.StatusUnauthorized)
		return
	}

	user, err := h.Storage.GetUser(r.Context(), req.UserID)
	if err != nil {
		h.JsonError(w, "User not found", http.StatusUnauthorized)
		return
	}

	if !user.TwoFactorEnabled {
		h.JsonError(w, "2FA is not enabled for this user", http.StatusBadRequest)
		return
	}

	valid := totp.Validate(req.Code, user.TwoFactorSecret)
	if !valid {
		h.JsonError(w, "Invalid 2FA code", http.StatusUnauthorized)
		return
	}

	// Issue final JWT
	finalToken := jwt.NewWithClaims(jwt.SigningMethodHS256,
		handlers.NewSessionClaims(user.ID, user.Username, string(user.Role), user.VHosts))

	tokenString, err := finalToken.SignedString([]byte(dbCfg.JWTSecret))
	if err != nil {
		h.JsonError(w, "Failed to generate token", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, sessionCookie(r, tokenString, handlers.SessionCookieMaxAge()))
	// A session and its CSRF token begin together: the token is only meaningful
	// while there is a cookie-authenticated session to protect.
	handlers.IssueCSRFToken(w, r)
	h.RecordAuditLog(r, "INFO", "User "+user.Username+" logged in (2FA)", "login", user.ID, "user", "", nil)

	w.Header().Set("Content-Type", "application/json")
	// Session token deliberately not returned; see the note in Login.
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (h *AuthHandler) GeneratePasswordHandler(w http.ResponseWriter, r *http.Request) {
	// Requires authentication OR initial setup
	if !h.IsFirstRun(r.Context()) {
		_, ok := r.Context().Value(handlers.UserContextKey).(*storage.User)
		if !ok {
			h.JsonError(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
	}

	password, err := h.GenerateRandomPassword(16)
	if err != nil {
		h.JsonError(w, "Failed to generate password", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"password": password})
}

func (h *AuthHandler) SanitizeUser(u *storage.User) {
	if u == nil {
		return
	}
	u.Password = ""
	u.TwoFactorSecret = ""
}

// Logout clears the session cookie.
//
// There was no logout endpoint before. The UI's logout button deleted the token
// it kept in localStorage and navigated to /login, which looked like a logout
// because the route guard then found no token — but the hermod_session cookie
// was untouched and stayed valid for its full 24 hours. Anyone with the browser
// could resume the session, and any request that relied on the cookie rather
// than the header never stopped being authenticated.
//
// Now that the cookie is the only credential, that gap is the difference
// between logging out and appearing to.
//
// Expiring the cookie is only half of it, and on its own the weaker half: it
// ends the session in this browser while the token itself stays valid, so a
// copy captured beforehand keeps working. So logout also revokes the session by
// its jti. See internal/api/handlers/revocation.go for where that state lives
// and what it costs.
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	// Revoke before clearing the cookie. Expiring the cookie ends the session
	// for this browser; revoking is what stops a copy of the token captured
	// beforehand from continuing to work.
	if claims, err := h.CurrentSessionClaims(r); err == nil && claims.TokenID != "" {
		expiry := time.Now().Add(24 * time.Hour)
		if claims.ExpiresAt != nil {
			expiry = claims.ExpiresAt.Time
		}
		if err := h.SessionRevoker().Revoke(r.Context(), claims.TokenID, expiry); err != nil {
			// The session is still revoked on this instance; the error means it
			// did not reach the others. Worth recording, not worth failing the
			// logout over — refusing to log out is the worse outcome.
			h.RecordAuditLog(r, "WARN", "Session revocation did not replicate: "+err.Error(),
				"logout", claims.UserID, "user", "", nil)
		}
	}

	// maxAge -1 deletes. The other attributes have to match the cookie that was
	// set at login or the browser treats it as a different cookie and keeps the
	// original — which is why both go through one builder.
	http.SetCookie(w, sessionCookie(r, "", -1))
	handlers.ClearCSRFToken(w, r)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "logged out"})
}

func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	userCtx, ok := r.Context().Value(handlers.UserContextKey).(*storage.User)
	if !ok {
		h.JsonError(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	user, err := h.Storage.GetUser(r.Context(), userCtx.ID)
	if err != nil {
		h.JsonError(w, "User not found", http.StatusNotFound)
		return
	}
	h.SanitizeUser(&user)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(user)
}

func (h *AuthHandler) UpdateMe(w http.ResponseWriter, r *http.Request) {
	userCtx, ok := r.Context().Value(handlers.UserContextKey).(*storage.User)
	if !ok {
		h.JsonError(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	var req struct {
		FullName string `json:"full_name"`
		Email    string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	user, err := h.Storage.GetUser(r.Context(), userCtx.ID)
	if err != nil {
		h.JsonError(w, "User not found", http.StatusNotFound)
		return
	}

	user.FullName = req.FullName
	user.Email = req.Email

	if err := h.Storage.UpdateUser(r.Context(), user); err != nil {
		h.JsonError(w, "Failed to update profile: "+err.Error(), http.StatusInternalServerError)
		return
	}

	h.SanitizeUser(&user)
	h.RecordAuditLog(r, "INFO", "Updated profile for "+user.Username, "update", user.ID, "user", "", user)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(user)
}

func (h *AuthHandler) ListVHosts(w http.ResponseWriter, r *http.Request) {
	role, vhosts := h.GetRoleAndVHosts(r)

	allVHosts, total, err := h.Storage.ListVHosts(r.Context(), storage.CommonFilter{})
	if err != nil {
		h.JsonError(w, "Failed to list vhosts", http.StatusInternalServerError)
		return
	}

	if role != "" && role != storage.RoleAdministrator {
		filtered := []storage.VHost{}
		for _, vh := range allVHosts {
			if h.HasVHostAccess(vh.Name, vhosts) {
				filtered = append(filtered, vh)
			}
		}
		allVHosts = filtered
		total = len(allVHosts)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"data":  allVHosts,
		"total": total,
	})
}

func (h *AuthHandler) GetVHost(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	vh, err := h.Storage.GetVHost(r.Context(), id)
	if err != nil {
		h.JsonError(w, "VHost not found", http.StatusNotFound)
		return
	}

	role, vhosts := h.GetRoleAndVHosts(r)
	if role != storage.RoleAdministrator {
		if !h.HasVHostAccess(vh.Name, vhosts) {
			h.JsonError(w, "Forbidden", http.StatusForbidden)
			return
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(vh)
}

func (h *AuthHandler) CreateVHost(w http.ResponseWriter, r *http.Request) {
	role, _ := h.GetRoleAndVHosts(r)
	if role != storage.RoleAdministrator {
		h.JsonError(w, "Forbidden", http.StatusForbidden)
		return
	}

	var vh storage.VHost
	if err := json.NewDecoder(r.Body).Decode(&vh); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}

	if vh.ID == "" {
		vh.ID = uuid.New().String()
	}

	if h.vhostNameTaken(r.Context(), vh.Name) {
		h.JsonError(w, "Another vhost is already named "+vh.Name, http.StatusConflict)
		return
	}

	if err := h.Storage.CreateVHost(r.Context(), vh); err != nil {
		h.JsonError(w, "Failed to create vhost: "+err.Error(), http.StatusInternalServerError)
		return
	}

	h.RecordAuditLog(r, "INFO", "Created vhost "+vh.Name, "create", vh.ID, "vhost", "", vh)

	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(vh)
}

func (h *AuthHandler) UpdateVHost(w http.ResponseWriter, r *http.Request) {
	role, _ := h.GetRoleAndVHosts(r)
	if role != storage.RoleAdministrator {
		h.JsonError(w, "Forbidden", http.StatusForbidden)
		return
	}

	id := r.PathValue("id")
	var vh storage.VHost
	if err := json.NewDecoder(r.Body).Decode(&vh); err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	vh.ID = id
	vh.Name = strings.TrimSpace(vh.Name)
	current, err := h.Storage.GetVHost(r.Context(), id)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			h.JsonError(w, "VHost not found", http.StatusNotFound)
			return
		}
		h.JsonError(w, "Failed to update vhost: "+err.Error(), http.StatusInternalServerError)
		return
	}
	// Only a new name is checked: a vhost saved under a name this would refuse
	// before the check existed keeps it, and its description stays editable.
	if vh.Name != current.Name {
		if err := validVHostName(vh.Name); err != nil {
			h.JsonError(w, err.Error(), http.StatusBadRequest)
			return
		}
	}

	// A new name is carried by storage to every workflow, source, sink, user,
	// secret and ML record of the vhost. Running workflows pick it up on the
	// worker's next sync, which restarts an engine whose vhost has changed.
	if err := h.Storage.UpdateVHost(r.Context(), vh); err != nil {
		switch {
		case errors.Is(err, storage.ErrVHostNameTaken):
			h.JsonError(w, "Another vhost is already named "+vh.Name, http.StatusConflict)
		case errors.Is(err, storage.ErrNotFound):
			h.JsonError(w, "VHost not found", http.StatusNotFound)
		default:
			h.JsonError(w, "Failed to update vhost: "+err.Error(), http.StatusInternalServerError)
		}
		return
	}

	h.RecordAuditLog(r, "INFO", "Updated vhost "+vh.Name, "update", vh.ID, "vhost", "", vh)

	// Links, pairings and rules are kept by name in settings, which storage
	// does not know about. The rename itself is done either way, so a
	// failure here is reported in the audit log rather than as a failed save.
	if vh.Name != current.Name && current.Name != "" && h.VHostRenamed != nil {
		by := "System"
		if u, ok := r.Context().Value(handlers.UserContextKey).(*storage.User); ok && u != nil {
			by = u.Username
		}
		if err := h.VHostRenamed(r.Context(), current.Name, vh.Name, by); err != nil {
			slog.Warn("vhost renamed, but its environment links did not follow", "from", current.Name, "to", vh.Name, "error", err)
			h.RecordAuditLog(r, "WARN", "Renamed vhost "+current.Name+" to "+vh.Name+", but its environment links and rules did not follow: "+err.Error(), "update", vh.ID, "vhost", "", nil)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(vh)
}

// usernameTaken reports whether a user other than the one with id exceptID
// already has the username.
//
// The stores hold usernames unique and refuse a second one with their own
// constraint error, which reached the caller as a 500 quoting it. Asking
// first turns the common case into an answer a person can act on. Two
// requests for one name at the same moment can still both pass this and one
// of them be refused by the store.
func (h *AuthHandler) usernameTaken(ctx context.Context, username, exceptID string) bool {
	if username == "" {
		return false
	}
	existing, err := h.Storage.GetUserByUsername(ctx, username)
	return err == nil && existing.ID != exceptID
}

// vhostNameTaken reports whether a vhost already has the name. See
// usernameTaken.
func (h *AuthHandler) vhostNameTaken(ctx context.Context, name string) bool {
	filter := storage.CommonFilter{Page: 1, Limit: handlers.MaxListPageSize}
	for {
		vhosts, total, err := h.Storage.ListVHosts(ctx, filter)
		if err != nil {
			return false
		}
		for _, vh := range vhosts {
			if vh.Name == name {
				return true
			}
		}
		if len(vhosts) == 0 || filter.Page*filter.Limit >= total {
			return false
		}
		filter.Page++
	}
}

// validVHostName reports what is wrong with a name a vhost is given. "all"
// is what a list filter sends to mean every vhost, so a vhost named that
// could not be filtered on by itself.
func validVHostName(name string) error {
	switch name {
	case "":
		return errors.New("a vhost needs a name")
	case "all":
		return errors.New(`"all" is reserved: it is how a filter asks for every vhost`)
	}
	return nil
}

func (h *AuthHandler) DeleteVHost(w http.ResponseWriter, r *http.Request) {
	role, _ := h.GetRoleAndVHosts(r)
	if role != storage.RoleAdministrator {
		h.JsonError(w, "Forbidden", http.StatusForbidden)
		return
	}

	id := r.PathValue("id")
	if err := h.Storage.DeleteVHost(r.Context(), id); err != nil {
		h.JsonError(w, "Failed to delete vhost", http.StatusInternalServerError)
		return
	}
	h.RecordAuditLog(r, "INFO", "Deleted vhost "+id, "delete", id, "vhost", "", nil)
	w.WriteHeader(http.StatusNoContent)
}
