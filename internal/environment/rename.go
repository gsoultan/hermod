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
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/hermod/internal/storage"
)

// A vhost renamed on a sending instance is renamed on the instance it
// promotes to as well, when the two had the same name: the sender asks
// over the link as soon as the rename is saved, and the receiving instance
// applies it under the vhost's approval rule, as it would a release.
//
// Everything a vhost holds moves with it in storage's own rename (one
// transaction on SQL). What storage does not know about -- links, pairings,
// rules and promotions here, all kept by vhost name in settings -- is moved
// by VHostRenamed, which every rename on either side goes through.

// Rename statuses. On the sending side a link's rename is pending until the
// receiving instance has answered; on the receiving side a rename waiting
// for an administrator is waiting.
const (
	RenamePending   = "pending"
	RenameWaiting   = "waiting"
	RenameDone      = "renamed"
	RenameRefused   = "refused"
	RenameDeclined  = "declined"
	RenameWithdrawn = "withdrawn"
)

// renameNeedsUpdate is the reason a rename stays pending when the receiving
// instance is from before renames followed.
const renameNeedsUpdate = "Production needs an update to follow vhost renames. Releases still land under its current name."

// keyRenames holds the renames linked instances asked of this one.
const keyRenames = "hermod.environment_vhost_renames"

// maxRenamesKept bounds that history; waiting renames are never dropped.
const maxRenamesKept = 200

// LinkRename is where a rename of the link's vhost stands on the instance
// the link promotes to.
type LinkRename struct {
	// To is the name asked for there.
	To     string `json:"to"`
	Status string `json:"status"`
	// Reason says why it is pending or was refused.
	Reason string    `json:"reason,omitempty"`
	By     string    `json:"by,omitempty"`
	At     time.Time `json:"at"`
	// DecidedBy is who approved or declined it there.
	DecidedBy string `json:"decided_by,omitempty"`
}

// VHostRename is a rename a linked instance asked of this one.
type VHostRename struct {
	ID        string    `json:"id"`
	PeerID    string    `json:"peer_id"`
	FromEnv   string    `json:"from_env"`
	From      string    `json:"from"`
	To        string    `json:"to"`
	Sender    string    `json:"sender,omitempty"`
	Status    string    `json:"status"`
	Reason    string    `json:"reason,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	DecidedBy string    `json:"decided_by,omitempty"`
	DecidedAt time.Time `json:"decided_at,omitzero"`
	// Workflows and Running count what the vhost held when it was renamed;
	// the running ones restart once under the new name.
	Workflows int `json:"workflows,omitempty"`
	Running   int `json:"running,omitempty"`
}

// RenameRequest asks the receiving instance to rename the vhost the link
// sends into. VHost is its name as the sender last knew it. Action is empty
// to ask, or "approve" or "decline" for an administrator of the sending
// instance deciding a waiting rename, named in By.
type RenameRequest struct {
	VHost  string `json:"vhost"`
	To     string `json:"to"`
	Sender string `json:"sender,omitempty"`
	Action string `json:"action,omitempty"`
	By     string `json:"by,omitempty"`
}

// RenameResult is where the rename stands there, and the vhost's name there
// now.
type RenameResult struct {
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
	VHost     string `json:"vhost"`
	DecidedBy string `json:"decided_by,omitempty"`
}

// Rename actions a sending instance relays.
const (
	RenameApprove = "approve"
	RenameDecline = "decline"
)

func loadRenames(ctx context.Context, s Settings) ([]VHostRename, error) {
	var out []VHostRename
	err := getJSON(ctx, s, keyRenames, &out)
	return out, err
}

func saveRenames(ctx context.Context, s Settings, rs []VHostRename) error {
	for len(rs) > maxRenamesKept {
		i := slices.IndexFunc(rs, func(r VHostRename) bool { return r.Status != RenameWaiting })
		if i < 0 {
			break
		}
		rs = slices.Delete(rs, i, i+1)
	}
	return putJSON(ctx, s, keyRenames, rs)
}

// VHostRenamed moves everything this service keeps under the vhost name
// from to the name to, after storage renamed the vhost: the links its
// workflows promote through, the pairings that send into it, its rules,
// pairing codes, vhost requests and promotions. A link whose vhost had the
// same name on the instance it promotes to is marked to rename it there too;
// by is who renamed it. Running it again for the same names changes nothing.
func (s *Service) VHostRenamed(ctx context.Context, from, to, by string) error {
	if from == to || from == "" || to == "" {
		return nil
	}
	s.mu.Lock()
	err := s.moveSettings(ctx, from, to, by)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if err := s.movePromotions(ctx, from, to); err != nil {
		return err
	}
	s.kickRenames()
	return nil
}

// moveSettings is VHostRenamed for what is kept in one setting each. The
// caller holds s.mu.
func (s *Service) moveSettings(ctx context.Context, from, to, by string) error {
	steps := []func() error{
		func() error { return s.moveLinks(ctx, from, to, by) },
		func() error {
			return renameIn(ctx, s.store, keyPeers, func(p *Peer) *string { return &p.VHost }, from, to)
		},
		func() error { return s.moveRule(ctx, from, to) },
		func() error {
			return renameIn(ctx, s.store, keyPairing, func(c *PairingCode) *string { return &c.VHost }, from, to)
		},
		func() error {
			return renameIn(ctx, s.store, keyVHostRequests, func(r *VHostRequest) *string { return &r.VHost }, from, to)
		},
		func() error { return s.moveWaitingRenames(ctx, from, to, by) },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// renameIn sets the vhost field picks to to in every entry of the list kept
// under key where it is from. The caller holds s.mu.
func renameIn[T any](ctx context.Context, st Settings, key string, field func(*T) *string, from, to string) error {
	return editJSON(ctx, st, key, func(list []T) []T {
		for i := range list {
			if v := field(&list[i]); *v == from {
				*v = to
			}
		}
		return list
	})
}

// moveRule moves the rule kept for vhost from to to, unless to already has
// one of its own.
func (s *Service) moveRule(ctx context.Context, from, to string) error {
	rules, err := loadRules(ctx, s.store)
	if err != nil {
		return err
	}
	v, ok := rules.ByVHost[from]
	if _, taken := rules.ByVHost[to]; !ok || taken {
		return nil
	}
	rules.ByVHost = maps.Clone(rules.ByVHost)
	delete(rules.ByVHost, from)
	rules.ByVHost[to] = v
	return putJSON(ctx, s.store, keyRules, rules)
}

// moveWaitingRenames makes a rename asked of this vhost that is still
// waiting ask to rename it from its new name; one asking for the name it
// now has is done.
func (s *Service) moveWaitingRenames(ctx context.Context, from, to, by string) error {
	return editJSON(ctx, s.store, keyRenames, func(rs []VHostRename) []VHostRename {
		for i := range rs {
			if rs[i].Status != RenameWaiting || rs[i].From != from {
				continue
			}
			rs[i].From = to
			if rs[i].To == to {
				rs[i].Status, rs[i].DecidedBy, rs[i].DecidedAt = RenameDone, by, s.now().UTC()
			}
		}
		return rs
	})
}

// moveLinks moves the links of vhost from to to, and decides for each
// whether the instance it promotes to should follow.
func (s *Service) moveLinks(ctx context.Context, from, to, by string) error {
	return editJSON(ctx, s.store, keyLinks, func(links []Link) []Link {
		for i := range links {
			l := &links[i]
			if l.VHost != from {
				continue
			}
			l.VHost = to
			l.Rename = s.followRename(*l, from, to, by)
		}
		return links
	})
}

// followRename is the rename l asks of the instance it promotes to after
// its vhost here was renamed from from to to: the new name when the two
// vhosts had the same name, or when an earlier rename there had not landed
// yet; nothing when they were named differently on purpose.
func (s *Service) followRename(l Link, from, to, by string) *LinkRename {
	unsettled := l.Rename != nil && l.Rename.To == from &&
		(l.Rename.Status == RenamePending || l.Rename.Status == RenameWaiting || l.Rename.Status == RenameRefused)
	if !unsettled && l.TargetVHost != from {
		return l.Rename
	}
	if l.Pending || l.TargetVHost == "" {
		return nil
	}
	if to == l.TargetVHost {
		// Renamed back to the name it has there. Never delivered: nothing to
		// undo. Waiting there: withdraw it by asking for the name it has.
		if unsettled && l.Rename.Status == RenameWaiting {
			return &LinkRename{To: to, Status: RenamePending, By: by, At: s.now().UTC()}
		}
		return nil
	}
	return &LinkRename{To: to, Status: RenamePending, By: by, At: s.now().UTC()}
}

// movePromotions moves the promotions kept under vhost from to to, and the
// workflow a promotion still waiting to deploy carries, which it would
// otherwise create in a vhost that no longer exists.
func (s *Service) movePromotions(ctx context.Context, from, to string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.movePromotionList(ctx, keyPromotions, from, to, true); err != nil {
		return err
	}
	return s.movePromotionList(ctx, keySent, from, to, false)
}

// movePromotionList moves the promotions kept under key; carried says
// whether those still to deploy hold a workflow body to move too.
func (s *Service) movePromotionList(ctx context.Context, key, from, to string, carried bool) error {
	var ps []Promotion
	if err := getJSON(ctx, s.store, key, &ps); err != nil {
		return err
	}
	changed := false
	for i := range ps {
		if vhostOf(ps[i].VHost) != from {
			continue
		}
		ps[i].VHost, changed = to, true
		if !carried || (ps[i].Status != StatusPending && ps[i].Status != StatusDeploying) {
			continue
		}
		if err := s.moveCarried(ctx, ps[i].ID, from, to); err != nil {
			return err
		}
	}
	if !changed {
		return nil
	}
	return putJSON(ctx, s.store, key, ps)
}

func (s *Service) moveCarried(ctx context.Context, id, from, to string) error {
	wf, err := loadPromotionWorkflow(ctx, s.store, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if vhostOf(wf.VHost) != from {
		return nil
	}
	wf.VHost = to
	return putJSON(ctx, s.store, keyPromotionBody+id, wf)
}

// editJSON loads the list kept under key, applies fn and saves the result.
// The caller holds s.mu.
func editJSON[T any](ctx context.Context, st Settings, key string, fn func([]T) []T) error {
	var list []T
	if err := getJSON(ctx, st, key, &list); err != nil {
		return err
	}
	if len(list) == 0 {
		return nil
	}
	return putJSON(ctx, st, key, fn(list))
}

// kickRenames tells Watch to deliver renames now rather than on its next
// tick.
func (s *Service) kickRenames() {
	select {
	case s.renameKick <- struct{}{}:
	default:
	}
}

// SyncRenames asks the instance each link promotes to for the rename the
// link is waiting on, and records the answer. A link that cannot reach it
// keeps its rename pending, to be asked again.
func (s *Service) SyncRenames(ctx context.Context) {
	links, err := loadLinks(ctx, s.store)
	if err != nil {
		slog.Warn("environment: reading links to deliver vhost renames", "error", err)
		return
	}
	for _, l := range links {
		if !renameUnsettled(l) {
			continue
		}
		if _, err := s.syncRename(ctx, l.ID, "", ""); err != nil && ctx.Err() == nil {
			slog.Warn("environment: delivering a vhost rename", "link", l.ID, "error", err)
		}
	}
}

func renameUnsettled(l Link) bool {
	return l.Rename != nil && (l.Rename.Status == RenamePending || l.Rename.Status == RenameWaiting)
}

// RetryRename asks again, now, for the rename link id is waiting on.
func (s *Service) RetryRename(ctx context.Context, id string) (Link, error) {
	return s.syncRename(ctx, id, "", "")
}

// DecideRename approves or declines, from here, the rename link id is
// waiting on there. The instance there must let this one decide, and its
// approval rule still applies to username.
func (s *Service) DecideRename(ctx context.Context, id string, approve bool, username string) (Link, error) {
	action := RenameDecline
	if approve {
		action = RenameApprove
	}
	return s.syncRename(ctx, id, action, username)
}

// syncRename sends link id's rename with action (empty to ask), decided by
// by, and records the answer. A refusal of a decision is returned as an
// error; any other failure leaves the rename pending.
func (s *Service) syncRename(ctx context.Context, id, action, by string) (Link, error) {
	l, token, err := s.link(ctx, id)
	if err != nil {
		return l, err
	}
	if l.Rename == nil {
		return l, fmt.Errorf("%w: the link to %s has no rename to send", ErrConflict, l.Name)
	}
	req := RenameRequest{VHost: l.TargetVHost, To: l.Rename.To, Sender: l.Rename.By, Action: action, By: by}
	res, callErr := s.remote.RenameVHost(ctx, l.URL, token, req)
	if callErr != nil && action != "" && refusal(callErr) {
		return l, remoteRefusal(callErr)
	}
	return s.recordRename(ctx, id, req.To, res, callErr)
}

// refusal reports whether err is the instance there turning the request
// down, rather than not answering it.
func refusal(err error) bool {
	if errors.Is(err, ErrForbidden) || errors.Is(err, ErrConflict) || errors.Is(err, ErrInvalid) || errors.Is(err, ErrNotFound) {
		return true
	}
	var re *RemoteError
	return errors.As(err, &re) && (re.Status == http.StatusBadRequest || re.Status == http.StatusForbidden || re.Status == http.StatusConflict)
}

// remoteRefusal maps the receiving instance's refusal of a relayed decision
// to the same kind of error here.
func remoteRefusal(err error) error {
	var re *RemoteError
	if !errors.As(err, &re) {
		return err
	}
	switch re.Status {
	case http.StatusForbidden:
		return fmt.Errorf("%w: %s", ErrForbidden, re.Message)
	case http.StatusConflict:
		return fmt.Errorf("%w: %s", ErrConflict, re.Message)
	}
	return fmt.Errorf("%w: %s", ErrInvalid, re.Message)
}

// recordRename saves on link id what the instance there answered about the
// rename to to, unless the link has since moved on to another name.
func (s *Service) recordRename(ctx context.Context, id, to string, res RenameResult, callErr error) (Link, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	links, err := loadLinks(ctx, s.store)
	if err != nil {
		return Link{}, err
	}
	i := slices.IndexFunc(links, func(x Link) bool { return x.ID == id })
	if i < 0 {
		return Link{}, ErrNotFound
	}
	l := &links[i]
	if l.Rename == nil || l.Rename.To != to {
		return *l, nil
	}
	l.Rename.At = s.now().UTC()
	switch {
	case callErr != nil:
		l.Rename.Status, l.Rename.Reason = pendingReason(callErr)
	case res.Status == RenameDone && res.VHost == l.TargetVHost:
		// The name it already had there: a rename withdrawn before it landed.
		l.Rename = nil
	default:
		l.Rename.Status, l.Rename.Reason, l.Rename.DecidedBy = res.Status, res.Reason, res.DecidedBy
		if res.VHost != "" {
			l.TargetVHost = res.VHost
		}
	}
	return *l, putJSON(ctx, s.store, keyLinks, links)
}

// pendingReason is the status and reason a rename keeps when the call
// failed: pending while it may still land, refused when the link itself is
// no longer accepted there.
func pendingReason(err error) (string, string) {
	var re *RemoteError
	if errors.As(err, &re) {
		switch re.Status {
		case http.StatusNotFound, http.StatusMethodNotAllowed:
			return RenamePending, renameNeedsUpdate
		case http.StatusUnauthorized:
			return RenameRefused, "The link is no longer accepted there; link this vhost again."
		}
	}
	return RenamePending, "Not reached yet: " + err.Error() + ". It is tried again every minute."
}

// PeerRename answers a rename peer asks of the vhost it sends into. It is
// applied at once when that vhost's releases need no approval, and
// otherwise waits for an administrator here -- or, when peer may decide,
// for one of its own, whose decision this also carries out. Asking again is
// harmless: the same rename is not recorded twice.
func (s *Service) PeerRename(ctx context.Context, peer Peer, req RenameRequest) (RenameResult, error) {
	here := peer.VHost
	refuse := func(why string) (RenameResult, error) {
		return RenameResult{Status: RenameRefused, Reason: why, VHost: here}, nil
	}
	switch {
	case here == "":
		return refuse("This link sends into every vhost here, so a rename is done here by hand.")
	case req.To == here:
		return s.withdrawRename(ctx, peer)
	case req.VHost != here:
		return refuse("The vhost this link sends into is named " + here + " here.")
	case slices.Contains(storage.SharedVHosts, here):
		return refuse(here + " is shared by every user here and keeps its name.")
	}
	if err := validNewVHostName(req.To); err != nil {
		return refuse(err.Error())
	}
	rec, err := s.askRename(ctx, peer, req)
	if err != nil {
		return RenameResult{}, err
	}
	switch req.Action {
	case "":
	case RenameApprove, RenameDecline:
		rec, err = s.peerDecideRename(ctx, peer, rec, req)
		if err != nil {
			return RenameResult{}, err
		}
	default:
		return RenameResult{}, fmt.Errorf("%w: unknown action %q", ErrInvalid, req.Action)
	}
	return renameResult(rec), nil
}

// validNewVHostName checks a name a rename asks for.
func validNewVHostName(name string) error {
	if err := ValidateVHostName(name); err != nil {
		return err
	}
	if slices.Contains(storage.SharedVHosts, name) {
		return fmt.Errorf("%w: %s is reserved here", ErrInvalid, name)
	}
	return nil
}

func renameResult(rec VHostRename) RenameResult {
	vhost := rec.From
	if rec.Status == RenameDone {
		vhost = rec.To
	}
	return RenameResult{Status: rec.Status, Reason: rec.Reason, VHost: vhost, DecidedBy: rec.DecidedBy}
}

// withdrawRename ends a rename peer asked for that is still waiting, now
// that it asks for the name the vhost already has.
func (s *Service) withdrawRename(ctx context.Context, peer Peer) (RenameResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := editJSON(ctx, s.store, keyRenames, func(rs []VHostRename) []VHostRename {
		for i := range rs {
			if rs[i].PeerID == peer.ID && rs[i].Status == RenameWaiting {
				rs[i].Status, rs[i].DecidedAt = RenameWithdrawn, s.now().UTC()
			}
		}
		return rs
	})
	return RenameResult{Status: RenameDone, VHost: peer.VHost}, err
}

// askRename records peer's rename, or finds the one already recorded, and
// applies it when the vhost's releases need no approval. A waiting rename
// to another name is replaced: only the latest name travels.
func (s *Service) askRename(ctx context.Context, peer Peer, req RenameRequest) (VHostRename, error) {
	rules, err := loadRules(ctx, s.store)
	if err != nil {
		return VHostRename{}, err
	}
	s.mu.Lock()
	rs, err := loadRenames(ctx, s.store)
	if err != nil {
		s.mu.Unlock()
		return VHostRename{}, err
	}
	i := slices.IndexFunc(rs, func(r VHostRename) bool {
		return r.PeerID == peer.ID && r.From == peer.VHost && (r.Status == RenameWaiting || (r.To == req.To && r.Status == RenameDeclined))
	})
	if i >= 0 && (rs[i].To == req.To || rs[i].Status != RenameWaiting) {
		rec := rs[i]
		s.mu.Unlock()
		return rec, nil
	}
	rec := VHostRename{ID: uuid.NewString(), PeerID: peer.ID, FromEnv: peer.Name, From: peer.VHost, To: req.To,
		Sender: cleanName(req.Sender, ""), Status: RenameWaiting, CreatedAt: s.now().UTC()}
	if len(rec.Sender) > maxDeciderName {
		rec.Sender = rec.Sender[:maxDeciderName]
	}
	if i >= 0 {
		rs[i].Status, rs[i].DecidedAt = RenameWithdrawn, s.now().UTC()
	}
	err = saveRenames(ctx, s.store, append(rs, rec))
	s.mu.Unlock()
	if err != nil {
		return VHostRename{}, err
	}
	if rules.For(peer.VHost).Approval == ApproveNone {
		return s.applyRename(ctx, rec.ID, "automatic")
	}
	return rec, nil
}

// peerDecideRename carries out a decision an administrator of the sending
// instance made about rec.
func (s *Service) peerDecideRename(ctx context.Context, peer Peer, rec VHostRename, req RenameRequest) (VHostRename, error) {
	if !peer.Decide {
		return rec, fmt.Errorf("%w: %s may not decide renames here; an administrator here has to", ErrForbidden, peer.Name)
	}
	by := strings.TrimSpace(req.By)
	if by == "" || len(by) > maxDeciderName {
		return rec, fmt.Errorf("%w: a decision needs the username of who made it", ErrInvalid)
	}
	who := by + " (via " + peer.Name + ")"
	if req.Action == RenameApprove {
		return s.approveRename(ctx, rec.ID, by, who)
	}
	return s.declineRename(ctx, rec.ID, who)
}

// Renames lists the renames linked instances asked of this one, newest
// first.
func (s *Service) Renames(ctx context.Context) ([]VHostRename, error) {
	rs, err := loadRenames(ctx, s.store)
	slices.Reverse(rs)
	return rs, err
}

// ApproveRename renames the vhost a waiting rename names. Under the
// admin_except_sender rule the person who renamed it on the sending
// instance cannot approve it.
func (s *Service) ApproveRename(ctx context.Context, id, username string) (VHostRename, error) {
	return s.approveRename(ctx, id, username, username)
}

func (s *Service) approveRename(ctx context.Context, id, username, by string) (VHostRename, error) {
	rec, err := s.waitingRename(ctx, id)
	if err != nil {
		return rec, err
	}
	rules, err := loadRules(ctx, s.store)
	if err != nil {
		return rec, err
	}
	if rules.For(rec.From).Approval == ApproveAnyAdminExceptSender && strings.EqualFold(rec.Sender, username) {
		return rec, fmt.Errorf("%w: you renamed it, so another admin has to approve it", ErrForbidden)
	}
	return s.applyRename(ctx, id, by)
}

// DeclineRename refuses a waiting rename. The vhost keeps its name, and the
// sending instance is told.
func (s *Service) DeclineRename(ctx context.Context, id, username string) (VHostRename, error) {
	return s.declineRename(ctx, id, username)
}

func (s *Service) declineRename(ctx context.Context, id, by string) (VHostRename, error) {
	return s.updateRename(ctx, id, func(r *VHostRename) error {
		if r.Status != RenameWaiting {
			return fmt.Errorf("%w: the rename is %s, not waiting", ErrConflict, r.Status)
		}
		r.Status, r.DecidedBy, r.DecidedAt = RenameDeclined, by, s.now().UTC()
		return nil
	})
}

func (s *Service) waitingRename(ctx context.Context, id string) (VHostRename, error) {
	rs, err := loadRenames(ctx, s.store)
	if err != nil {
		return VHostRename{}, err
	}
	i := slices.IndexFunc(rs, func(r VHostRename) bool { return r.ID == id })
	if i < 0 {
		return VHostRename{}, ErrNotFound
	}
	if rs[i].Status != RenameWaiting {
		return rs[i], fmt.Errorf("%w: the rename is %s, not waiting", ErrConflict, rs[i].Status)
	}
	return rs[i], nil
}

func (s *Service) updateRename(ctx context.Context, id string, fn func(*VHostRename) error) (VHostRename, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rs, err := loadRenames(ctx, s.store)
	if err != nil {
		return VHostRename{}, err
	}
	i := slices.IndexFunc(rs, func(r VHostRename) bool { return r.ID == id })
	if i < 0 {
		return VHostRename{}, ErrNotFound
	}
	if err := fn(&rs[i]); err != nil {
		return rs[i], err
	}
	return rs[i], saveRenames(ctx, s.store, rs)
}

// applyRename renames the vhost rename id names, through storage's own
// rename, which moves everything the vhost holds and lets the worker
// restart its running workflows under the new name. A name taken since it
// was asked refuses it; the vhost keeps its name.
func (s *Service) applyRename(ctx context.Context, id, by string) (VHostRename, error) {
	rec, err := s.waitingRename(ctx, id)
	if err != nil {
		return rec, err
	}
	vhosts, _, err := s.store.ListVHosts(ctx, storage.CommonFilter{Limit: maxListed})
	if err != nil {
		return rec, err
	}
	named := func(name string) int {
		return slices.IndexFunc(vhosts, func(v storage.VHost) bool { return v.Name == name })
	}
	var refused string
	switch from, to := named(rec.From), named(rec.To); {
	case to >= 0:
		refused = "A vhost named " + rec.To + " already exists here, so " + rec.From + " kept its name."
	case from < 0:
		refused = "There is no vhost named " + rec.From + " here any more."
	default:
		workflows, running := s.countWorkflows(ctx, rec.From)
		v := vhosts[from]
		v.Name = rec.To
		if err := s.store.UpdateVHost(ctx, v); err != nil {
			if !errors.Is(err, storage.ErrVHostNameTaken) {
				return rec, fmt.Errorf("renaming vhost %s to %s: %w", rec.From, rec.To, err)
			}
			refused = "A vhost named " + rec.To + " already exists here, so " + rec.From + " kept its name."
			break
		}
		if err := s.VHostRenamed(ctx, rec.From, rec.To, by); err != nil {
			return rec, fmt.Errorf("vhost %s was renamed to %s, but moving its links and rules failed: %w", rec.From, rec.To, err)
		}
		return s.updateRename(ctx, id, func(r *VHostRename) error {
			r.Status, r.DecidedBy, r.DecidedAt, r.Reason = RenameDone, by, s.now().UTC(), ""
			r.From, r.Workflows, r.Running = rec.From, workflows, running
			return nil
		})
	}
	return s.updateRename(ctx, id, func(r *VHostRename) error {
		if r.Status != RenameWaiting {
			return fmt.Errorf("%w: the rename is %s, not waiting", ErrConflict, r.Status)
		}
		r.Status, r.Reason, r.DecidedBy, r.DecidedAt = RenameRefused, refused, by, s.now().UTC()
		return nil
	})
}

// countWorkflows counts the workflows in vhost and how many of them run.
func (s *Service) countWorkflows(ctx context.Context, vhost string) (total, running int) {
	wfs, _, err := s.store.ListWorkflows(ctx, storage.CommonFilter{VHost: vhost, Limit: maxListed})
	if err != nil {
		return 0, 0
	}
	for _, wf := range wfs {
		if vhostOf(wf.VHost) != vhost {
			continue
		}
		total++
		if wf.Active {
			running++
		}
	}
	return total, running
}
