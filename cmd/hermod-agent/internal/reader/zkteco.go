// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package reader

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strconv"
	"time"

	"github.com/gsoultan/hermod/cmd/hermod-agent/internal/zkteco"
	pb "github.com/gsoultan/hermod/pkg/agent/proto"
)

// ZKTeco defaults, as the settings document them.
const (
	defaultZKTecoCheck   = 60 * time.Second
	minZKTecoCheck       = 10 * time.Second
	defaultZKTecoTimeout = 5 * time.Second
	zkTecoUsersEvery     = time.Hour
	zkTecoPort           = "4370"
	zkWallClock          = "2006-01-02T15:04:05"
)

// ZKTecoClient is the session with a clock that the reader needs.
type ZKTecoClient interface {
	Info(ctx context.Context) (zkteco.Info, error)
	Sizes(ctx context.Context) (zkteco.Sizes, error)
	Clock(ctx context.Context) (time.Time, error)
	Punches(ctx context.Context) ([]zkteco.Punch, error)
	Users(ctx context.Context) ([]zkteco.User, error)
	Listen(ctx context.Context) error
	Next(ctx context.Context) ([]zkteco.Punch, error)
	Close() error
}

// ZKTecoCursor is how far the reader has read a clock's log: the time of the
// newest punch written, the punches written at exactly that time, and how
// many punches the log held. It is saved after each write, so a restart does
// not send the log again.
type ZKTecoCursor struct {
	Time  string   `json:"time"`
	Seen  []string `json:"seen"`
	Count int      `json:"count"`
}

// ZKTecoConfig is one clock to read.
type ZKTecoConfig struct {
	Settings *pb.ZktecoSettings
	// Dial opens a session; nil means zkteco.Dial.
	Dial func(ctx context.Context, addr string, opt zkteco.Options) (ZKTecoClient, error)
	// Write stores records durably. The cursor moves only after it returns
	// nil, so a punch is never counted as sent before it is on disk.
	Write func(records [][]byte) error
	// LoadCursor and SaveCursor keep the cursor across restarts.
	LoadCursor func() (ZKTecoCursor, bool)
	SaveCursor func(ZKTecoCursor) error
	OnStatus   func(Status, error)
	// OnDevice receives what the clock reported, and why it cannot be read.
	OnDevice func(*pb.ZktecoStatus)
	// CheckEvery overrides the settings' interval; for tests.
	CheckEvery time.Duration
	// MinBackoff and MaxBackoff bound the wait between attempts to reach the
	// clock. Defaults 1 s and 30 s.
	MinBackoff, MaxBackoff time.Duration
}

func (c *ZKTecoConfig) status(s Status, err error) {
	if c.OnStatus != nil {
		c.OnStatus(s, err)
	}
}

func (c *ZKTecoConfig) device(st *pb.ZktecoStatus) {
	if c.OnDevice != nil {
		c.OnDevice(st)
	}
}

// ZKTecoAddress is the clock's address with port 4370 when none is given.
func ZKTecoAddress(addr string) string {
	if _, _, err := net.SplitHostPort(addr); err == nil {
		return addr
	}
	return net.JoinHostPort(addr, zkTecoPort)
}

// RunZKTeco reads a ZKTeco clock until ctx ends: it sends punches newer than
// its cursor, live when the settings ask and from the log on every check,
// and reconnects with backoff after a failure. It only reads the clock.
func RunZKTeco(ctx context.Context, cfg ZKTecoConfig) {
	if cfg.Dial == nil {
		cfg.Dial = func(ctx context.Context, addr string, opt zkteco.Options) (ZKTecoClient, error) {
			return zkteco.Dial(ctx, addr, opt)
		}
	}
	if cfg.MinBackoff <= 0 {
		cfg.MinBackoff = time.Second
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = 30 * time.Second
	}
	wait := cfg.MinBackoff
	for ctx.Err() == nil {
		r := &zkRun{cfg: &cfg}
		read, err := r.session(ctx)
		if ctx.Err() != nil {
			return
		}
		cfg.status(StatusDisconnected, err)
		cfg.device(&pb.ZktecoStatus{Error: errText(err)})
		if read {
			wait = cfg.MinBackoff
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, cfg.MaxBackoff)
	}
}

func errText(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, zkteco.ErrCommKey):
		return "the clock refused the Comm key"
	default:
		return err.Error()
	}
}

// zkRun is one session with the clock.
type zkRun struct {
	cfg       *ZKTecoConfig
	c         ZKTecoClient
	info      zkteco.Info
	cursor    ZKTecoCursor
	users     map[int]zkteco.User
	usersAt   time.Time
	lastPunch string
}

func (r *zkRun) settings() *pb.ZktecoSettings { return r.cfg.Settings }

func (r *zkRun) options() zkteco.Options {
	s := r.settings()
	opt := zkteco.Options{CommKey: s.GetCommKey(), Timeout: time.Duration(s.GetTimeoutMs()) * time.Millisecond}
	if opt.Timeout <= 0 {
		opt.Timeout = defaultZKTecoTimeout
	}
	if s.GetUdp() {
		opt.Network = "udp"
	}
	return opt
}

func (r *zkRun) checkEvery() time.Duration {
	if r.cfg.CheckEvery > 0 {
		return r.cfg.CheckEvery
	}
	every := time.Duration(r.settings().GetCheckIntervalS()) * time.Second
	if every <= 0 {
		every = defaultZKTecoCheck
	}
	return max(every, minZKTecoCheck)
}

// session connects, reads the log, then follows it until a request fails.
// It reports whether it read the clock at all.
func (r *zkRun) session(ctx context.Context) (bool, error) {
	c, err := r.cfg.Dial(ctx, ZKTecoAddress(r.settings().GetAddress()), r.options())
	if err != nil {
		return false, err
	}
	r.c = c
	defer func() { _ = c.Close() }()
	if r.info, err = c.Info(ctx); err != nil {
		return false, err
	}
	r.cfg.status(StatusReading, nil)
	if err := r.check(ctx); err != nil {
		return false, err
	}
	live := r.settings().GetLive()
	if live {
		if err := c.Listen(ctx); err != nil {
			return true, err
		}
	}
	for {
		next := time.Now().Add(r.checkEvery())
		if live {
			if err := r.follow(ctx, next); err != nil {
				return true, err
			}
		} else {
			select {
			case <-ctx.Done():
				return true, ctx.Err()
			case <-time.After(time.Until(next)):
			}
		}
		if err := r.check(ctx); err != nil {
			return true, err
		}
	}
}

// follow writes live punches until the next log check is due.
func (r *zkRun) follow(ctx context.Context, until time.Time) error {
	wctx, cancel := context.WithDeadline(ctx, until)
	defer cancel()
	for {
		punches, err := r.c.Next(wctx)
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return nil
		}
		if err != nil {
			return err
		}
		if err := r.write(punches, r.cursor.Count+len(punches)); err != nil {
			return err
		}
		r.report(ctx, nil)
	}
}

// check reads the whole log and writes what is newer than the cursor.
func (r *zkRun) check(ctx context.Context) error {
	if err := r.refreshUsers(ctx); err != nil {
		return err
	}
	punches, err := r.c.Punches(ctx)
	if err != nil {
		return err
	}
	if !r.loaded() {
		if err := r.start(punches); err != nil {
			return err
		}
	}
	if len(punches) < r.cursor.Count {
		r.cursor = ZKTecoCursor{} // the log was cleared on the device
	}
	if err := r.write(punches, len(punches)); err != nil {
		return err
	}
	r.report(ctx, punches)
	return nil
}

// loaded loads the saved cursor once per session; false means there is none.
func (r *zkRun) loaded() bool {
	if r.cursor.Time != "" || r.cursor.Count > 0 {
		return true
	}
	if r.cfg.LoadCursor == nil {
		return false
	}
	c, ok := r.cfg.LoadCursor()
	if ok {
		r.cursor = c
	}
	return ok
}

// start sets the first cursor: before every punch, or after the ones
// already on the clock unless the settings ask for them.
func (r *zkRun) start(punches []zkteco.Punch) error {
	if r.settings().GetFromStart() || len(punches) == 0 {
		return nil
	}
	r.cursor = ZKTecoCursor{}
	r.advance(punches)
	r.cursor.Count = len(punches)
	return r.save()
}

// write sends the punches newer than the cursor, oldest first, then moves
// the cursor past them. count is the log's size after them.
func (r *zkRun) write(punches []zkteco.Punch, count int) error {
	fresh := r.newer(punches)
	if len(fresh) > 0 {
		recs := make([][]byte, len(fresh))
		for i, p := range fresh {
			recs[i] = r.record(p)
		}
		if err := r.cfg.Write(recs); err != nil {
			return err
		}
	}
	prev := r.cursor
	r.advance(fresh)
	r.cursor.Count = count
	if len(fresh) == 0 && prev.Count == count {
		return nil
	}
	return r.save()
}

func (r *zkRun) save() error {
	if r.cfg.SaveCursor == nil {
		return nil
	}
	return r.cfg.SaveCursor(r.cursor)
}

// newer is the punches after the cursor, in time order.
func (r *zkRun) newer(punches []zkteco.Punch) []zkteco.Punch {
	var out []zkteco.Punch
	for _, p := range punches {
		t := p.Time.Format(zkWallClock)
		if t > r.cursor.Time || (t == r.cursor.Time && !slices.Contains(r.cursor.Seen, r.key(p))) {
			out = append(out, p)
		}
	}
	slices.SortStableFunc(out, func(a, b zkteco.Punch) int { return a.Time.Compare(b.Time) })
	return out
}

// advance moves the cursor to the newest of punches, in time order.
func (r *zkRun) advance(punches []zkteco.Punch) {
	for _, p := range punches {
		t := p.Time.Format(zkWallClock)
		switch {
		case t > r.cursor.Time:
			r.cursor.Time, r.cursor.Seen = t, []string{r.key(p)}
		case t == r.cursor.Time:
			r.cursor.Seen = append(r.cursor.Seen, r.key(p))
		}
		r.lastPunch = max(r.lastPunch, t)
	}
}

// key tells two punches at the same second apart.
func (r *zkRun) key(p zkteco.Punch) string {
	return r.userID(p) + "|" + strconv.Itoa(p.State) + "|" + strconv.Itoa(p.Verify)
}

func (r *zkRun) userID(p zkteco.Punch) string {
	if p.UserID != "" {
		return p.UserID
	}
	if u, ok := r.users[p.UID]; ok && u.UserID != "" {
		return u.UserID
	}
	return strconv.Itoa(p.UID)
}

// zkRecord is the record a punch becomes: the clock's raw values.
type zkRecord struct {
	Type       string `json:"type"`
	DeviceSN   string `json:"device_sn"`
	UID        int    `json:"uid"`
	UserID     string `json:"user_id"`
	Name       string `json:"name,omitempty"`
	Time       string `json:"time"`
	VerifyCode int    `json:"verify_code"`
	StateCode  int    `json:"state_code"`
	WorkCode   int    `json:"work_code"`
}

func (r *zkRun) record(p zkteco.Punch) []byte {
	rec := zkRecord{Type: "attendance", DeviceSN: r.info.SerialNumber, UID: p.UID, UserID: r.userID(p),
		Time: p.Time.Format(zkWallClock), VerifyCode: p.Verify, StateCode: p.State, WorkCode: p.WorkCode}
	if u, ok := r.userByPIN(rec.UserID, p.UID); ok {
		rec.Name = u.Name
	}
	b, _ := json.Marshal(rec) // plain fields cannot fail
	return b
}

func (r *zkRun) userByPIN(pin string, uid int) (zkteco.User, bool) {
	if u, ok := r.users[uid]; ok && uid != 0 {
		return u, true
	}
	for _, u := range r.users {
		if u.UserID == pin {
			return u, true
		}
	}
	return zkteco.User{}, false
}

// refreshUsers reads the user list when the settings ask and it is due.
func (r *zkRun) refreshUsers(ctx context.Context) error {
	if !r.settings().GetReadUsers() || (!r.usersAt.IsZero() && time.Since(r.usersAt) < zkTecoUsersEvery) {
		return nil
	}
	users, err := r.c.Users(ctx)
	if err != nil {
		return err
	}
	r.users = make(map[int]zkteco.User, len(users))
	for _, u := range users {
		r.users[u.UID] = u
	}
	r.usersAt = time.Now()
	return nil
}

// report tells the agent what the clock looks like now. A failure to read
// the sizes or clock is left out rather than ending the session.
func (r *zkRun) report(ctx context.Context, punches []zkteco.Punch) {
	st := &pb.ZktecoStatus{SerialNumber: r.info.SerialNumber, Model: r.info.Model, Firmware: r.info.Firmware,
		Platform: r.info.Platform, LastPunch: r.lastPunch}
	for _, p := range punches {
		st.LastPunch = max(st.LastPunch, p.Time.Format(zkWallClock))
	}
	r.lastPunch = st.LastPunch
	if s, err := r.c.Sizes(ctx); err == nil {
		st.Users, st.Punches, st.PunchCapacity = uint32(s.Users), uint32(s.Punches), uint32(s.PunchCapacity)
	}
	if t, err := r.c.Clock(ctx); err == nil {
		st.Clock, st.ClockReadUnixMs = t.Format(zkWallClock), time.Now().UnixMilli()
	}
	r.cfg.device(st)
}
