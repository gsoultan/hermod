// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package environment

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/hermod/internal/storage"
)

const (
	keyConnectRequests = "hermod.environment_connect_requests"
	// maxConnectRequests bounds what anyone who may promote can make an
	// administrator read: one per vhost, and only for a vhost with no route.
	maxConnectRequests = 100
)

// ConnectRequest asks an administrator to connect a vhost that promotes
// nowhere, made by someone who may promote from it but not connect it.
type ConnectRequest struct {
	ID           string    `json:"id"`
	VHost        string    `json:"vhost"`
	WorkflowID   string    `json:"workflow_id"`
	WorkflowName string    `json:"workflow_name"`
	RequestedBy  string    `json:"requested_by"`
	RequestedAt  time.Time `json:"requested_at"`
}

func loadConnectRequests(ctx context.Context, st Settings) ([]ConnectRequest, error) {
	var out []ConnectRequest
	return out, getJSON(ctx, st, keyConnectRequests, &out)
}

// RequestConnect asks an administrator to connect the vhost workflowID is
// in. The vhost comes from the workflow, never from the caller, and mayUse
// says whether the caller may act in it. Asking again for a vhost already
// asked for returns the first request.
func (s *Service) RequestConnect(ctx context.Context, workflowID, username string, mayUse func(vhost string) bool) (ConnectRequest, error) {
	wf, err := s.store.GetWorkflow(ctx, workflowID)
	if errors.Is(err, storage.ErrNotFound) {
		return ConnectRequest{}, fmt.Errorf("workflow %s: %w", workflowID, ErrNotFound)
	}
	if err != nil {
		return ConnectRequest{}, err
	}
	vhost := vhostOf(wf.VHost)
	if !mayUse(vhost) {
		return ConnectRequest{}, fmt.Errorf("%w: you do not have access to vhost %s", ErrForbidden, vhost)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	links, err := loadLinks(ctx, s.store)
	if err != nil {
		return ConnectRequest{}, err
	}
	if _, ok := s.linkFor(links, vhost); ok {
		return ConnectRequest{}, fmt.Errorf("%w: vhost %s already promotes somewhere", ErrConflict, vhost)
	}
	reqs, err := loadConnectRequests(ctx, s.store)
	if err != nil {
		return ConnectRequest{}, err
	}
	reqs = s.open(reqs, links)
	if i := slices.IndexFunc(reqs, func(r ConnectRequest) bool { return r.VHost == vhost }); i >= 0 {
		return reqs[i], nil
	}
	if len(reqs) >= maxConnectRequests {
		return ConnectRequest{}, fmt.Errorf("%w: too many requests are waiting; ask an administrator to clear them", ErrConflict)
	}
	req := ConnectRequest{
		ID: uuid.NewString(), VHost: vhost, WorkflowID: wf.ID, WorkflowName: wf.Name,
		RequestedBy: username, RequestedAt: s.now().UTC(),
	}
	return req, putJSON(ctx, s.store, keyConnectRequests, append(reqs, req))
}

// ConnectRequests lists the requests still open: one whose vhost has since
// been connected was answered, and is left out.
func (s *Service) ConnectRequests(ctx context.Context) ([]ConnectRequest, error) {
	reqs, err := loadConnectRequests(ctx, s.store)
	if err != nil {
		return nil, err
	}
	links, err := loadLinks(ctx, s.store)
	if err != nil {
		return nil, err
	}
	return s.open(reqs, links), nil
}

// open drops the requests whose vhost has since been connected: they were
// answered.
func (s *Service) open(reqs []ConnectRequest, links []Link) []ConnectRequest {
	return slices.DeleteFunc(reqs, func(r ConnectRequest) bool {
		_, ok := s.linkFor(links, r.VHost)
		return ok
	})
}

// DismissConnectRequest removes a request without connecting its vhost.
func (s *Service) DismissConnectRequest(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	reqs, err := loadConnectRequests(ctx, s.store)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(reqs, func(r ConnectRequest) bool { return r.ID == id })
	if i < 0 {
		return ErrNotFound
	}
	return putJSON(ctx, s.store, keyConnectRequests, slices.Delete(reqs, i, i+1))
}

// askedFor returns the open request for vhost, if any.
func askedFor(reqs []ConnectRequest, vhost string) *ConnectRequest {
	i := slices.IndexFunc(reqs, func(r ConnectRequest) bool { return r.VHost == vhost })
	if i < 0 {
		return nil
	}
	return &reqs[i]
}
