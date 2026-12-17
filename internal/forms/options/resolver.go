// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package options

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
	"golang.org/x/sync/singleflight"
)

// staleFor is how long the last choices that loaded are still served when
// loading them again fails, so an API that is down for a minute does not
// empty a public form.
const staleFor = 24 * time.Hour

// maxCached bounds the cache; past it the oldest entry goes.
const maxCached = 500

// Databases opens the pool of a saved connection by its id.
type Databases interface {
	GetSourceConfig(ctx context.Context, id string) (storage.Source, error)
	GetOrOpenDBByID(ctx context.Context, id string) (*sql.DB, string, error)
}

// Secrets expands {{secret.NAME}} and {{env.NAME}} references for a vhost.
type Secrets interface {
	ResolveSecrets(ctx context.Context, vhost string, config map[string]string) (map[string]string, error)
}

// Resolver loads choices and keeps them for each source's cache time.
type Resolver struct {
	Client    *http.Client
	Databases Databases
	Secrets   Secrets
	Now       func() time.Time

	mu    sync.Mutex
	cache map[string]entry
	calls singleflight.Group
}

type entry struct {
	options []Option
	loaded  time.Time
	ttl     time.Duration
}

// NewResolver builds a resolver on the option API client.
func NewResolver(dbs Databases, secrets Secrets) *Resolver {
	return &Resolver{Client: NewClient(), Databases: dbs, Secrets: secrets}
}

func (r *Resolver) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Resolve returns a source's choices for a form in vhost: from the cache
// while they are fresh, else loaded again. When loading fails, choices that
// loaded within staleFor are returned with no error.
func (r *Resolver) Resolve(ctx context.Context, vhost string, s Source) ([]Option, error) {
	key := cacheKey(vhost, s)
	cached, ok := r.cached(key)
	if ok && r.now().Sub(cached.loaded) < cached.ttl {
		return cached.options, nil
	}
	v, err, _ := r.calls.Do(key, func() (any, error) {
		return r.Load(context.WithoutCancel(ctx), vhost, s)
	})
	if err != nil {
		if ok && r.now().Sub(cached.loaded) < staleFor {
			return cached.options, nil
		}
		return nil, err
	}
	opts, _ := v.([]Option)
	r.store(key, entry{options: opts, loaded: r.now(), ttl: time.Duration(s.ttlSeconds()) * time.Second})
	return opts, nil
}

// Load reads a source's choices now, past the cache. The builder's Test
// button uses it.
func (r *Resolver) Load(ctx context.Context, vhost string, s Source) ([]Option, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout+5*time.Second)
	defer cancel()
	switch s.Kind {
	case KindAPI:
		return r.loadAPI(ctx, vhost, s)
	case KindDatabase:
		return r.loadDatabase(ctx, vhost, s)
	}
	return nil, errors.New("this field's choices are typed in, not loaded")
}

func (r *Resolver) loadAPI(ctx context.Context, vhost string, s Source) ([]Option, error) {
	// The address, body and headers may carry {{secret.NAME}}: resolved here,
	// for the form's own vhost, and never sent to the browser.
	refs := map[string]string{"url": s.URL, "body": s.Body}
	for k, v := range s.Headers {
		refs["header:"+k] = v
	}
	if r.Secrets != nil {
		resolved, err := r.Secrets.ResolveSecrets(ctx, vhost, refs)
		if err != nil {
			return nil, fmt.Errorf("resolving the API's secrets: %w", err)
		}
		refs = resolved
	}
	s.URL, s.Body = refs["url"], refs["body"]
	headers := make(map[string]string, len(s.Headers))
	for k := range s.Headers {
		headers[k] = refs["header:"+k]
	}
	client := r.Client
	if client == nil {
		client = NewClient()
	}
	return fetchAPI(ctx, client, s, headers)
}

func (r *Resolver) loadDatabase(ctx context.Context, vhost string, s Source) ([]Option, error) {
	if r.Databases == nil {
		return nil, errors.New("database connections are not available")
	}
	src, err := r.Databases.GetSourceConfig(ctx, s.SourceID)
	if err != nil {
		return nil, errors.New("the database connection was not found")
	}
	if !sameVHost(src.VHost, vhost) {
		// Reported as not found: a form must not learn of another vhost's connection.
		return nil, errors.New("the database connection was not found")
	}
	// A CDC connection is allowed, unlike a db_lookup's: that rule is about a
	// query per message, and this one runs once per cache time.
	db, driver, err := r.Databases.GetOrOpenDBByID(ctx, s.SourceID)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", src.Name, err)
	}
	return queryDatabase(ctx, db, driver, s)
}

// sameVHost: "", "default" and "all" all name the default vhost.
func sameVHost(a, b string) bool {
	norm := func(v string) string {
		if v == "" || v == "all" {
			return "default"
		}
		return v
	}
	return norm(a) == norm(b)
}

func cacheKey(vhost string, s Source) string {
	b, _ := json.Marshal(s)
	sum := sha256.Sum256(append([]byte(vhost+"\x00"), b...))
	return hex.EncodeToString(sum[:])
}

func (r *Resolver) cached(key string) (entry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.cache[key]
	return e, ok
}

func (r *Resolver) store(key string, e entry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cache == nil {
		r.cache = map[string]entry{}
	}
	if _, exists := r.cache[key]; !exists && len(r.cache) >= maxCached {
		oldest := ""
		for k, v := range r.cache {
			if oldest == "" || v.loaded.Before(r.cache[oldest].loaded) {
				oldest = k
			}
		}
		delete(r.cache, oldest)
	}
	r.cache[key] = e
}
