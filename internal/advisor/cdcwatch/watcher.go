// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package cdcwatch

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gsoultan/caduceus/stdlib"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/source/mysql"
	"github.com/gsoultan/hermod/pkg/infra/pgxutil"
)

// Store is the part of storage the watcher reads.
type Store interface {
	SettingReader
	ListSources(ctx context.Context, filter storage.CommonFilter) ([]storage.Source, int, error)
	ListWorkflows(ctx context.Context, filter storage.CommonFilter) ([]storage.Workflow, int, error)
}

// Deps are what the watcher works through. Store and Locate are required.
type Deps struct {
	// Store returns the current storage; nil before setup.
	Store func() Store
	// Locate gives a source's database/sql driver and connection string with
	// its secrets resolved.
	Locate func(ctx context.Context, src storage.Source) (driver, connStr string, err error)
	// Check checks one database. Nil opens a connection of its own, runs
	// Run and closes it.
	Check func(ctx context.Context, driver, connStr string, in Input) (Report, error)
	// Alert sends a notification at level ERROR, WARN or INFO. Nil sends
	// none.
	Alert func(ctx context.Context, level, title, message string)
	// BaseURL is where the UI is reached, for links; "" for none.
	BaseURL func(ctx context.Context) string
	Now     func() time.Time
}

// SourceRef names a source on a checked database.
type SourceRef struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Type  string `json:"type"`
	VHost string `json:"vhost"`
}

// Entry is the latest check of one database.
type Entry struct {
	// Key is the database's credential-free identity (Target.Key).
	Key     string      `json:"key"`
	Engine  Engine      `json:"engine"`
	Sources []SourceRef `json:"sources"`
	Report  *Report     `json:"report,omitempty"`
	// Error says why the database could not be checked.
	Error     string    `json:"error,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
}

// Watcher checks every source database on a schedule, keeps the latest
// result for Home and the Connections list, and sends an alert when a
// problem appears, gets worse or clears. One goroutine runs it (Run).
type Watcher struct {
	deps Deps

	mu      sync.RWMutex
	latest  map[string]Entry
	since   map[string]map[string]time.Time // key -> slot -> first seen unread
	alerted map[string]Status               // key + "\x00" + holder -> status alerted at
}

// NewWatcher builds a watcher; nothing runs until Run or Scan.
func NewWatcher(d Deps) *Watcher {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Check == nil {
		d.Check = checkDatabase
	}
	return &Watcher{deps: d, latest: map[string]Entry{}, since: map[string]map[string]time.Time{}, alerted: map[string]Status{}}
}

// startDelay leaves a starting server alone for a minute before the first
// check: it has flows to start.
const startDelay = time.Minute

// Run checks every Settings.Interval until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	timer := time.NewTimer(startDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		w.Scan(ctx)
		timer.Reset(w.settings(ctx).Interval())
	}
}

func (w *Watcher) store() Store {
	if w.deps.Store == nil {
		return nil
	}
	return w.deps.Store()
}

func (w *Watcher) settings(ctx context.Context) Settings {
	st := w.store()
	if st == nil {
		return Settings{}
	}
	return LoadSettings(ctx, st)
}

// group is the sources on one database.
type group struct {
	target  Target
	engine  Engine
	first   Located
	sources []SourceRef
}

// Scan checks every source database once, one after another, so a scan
// holds at most one connection at a time.
func (w *Watcher) Scan(ctx context.Context) {
	st := w.store()
	if st == nil {
		return
	}
	settings := LoadSettings(ctx, st)
	if settings.Off {
		w.forgetAll()
		return
	}
	located, groups, failed := w.locateAll(ctx, st)
	workflows, _, _ := st.ListWorkflows(ctx, storage.CommonFilter{})
	seen := map[string]bool{}
	for _, g := range groups {
		seen[g.target.Key] = true
		entry := w.checkGroup(ctx, g, located, workflows, settings.Thresholds())
		w.alertChanges(ctx, entry)
	}
	for _, e := range failed {
		seen[e.Key] = true
		w.store1(e)
	}
	w.forgetExcept(seen)
}

func watchable(src storage.Source) (Engine, bool) {
	switch src.Type {
	case "postgres":
		return EnginePostgres, true
	case "mssql":
		return EngineSQLServer, true
	case "mysql", "mariadb":
		return EngineMySQL, true
	case "mongodb":
		return EngineMongoDB, true
	case "oracle":
		return EngineOracle, true
	default:
		return "", false
	}
}

// pollsOnly reports whether src is on an engine watched only for the place a
// flow reads on from, and has none because it polls. Nothing on its database
// is worth a connection then.
func pollsOnly(src storage.Source) bool {
	return (src.Type == "mongodb" || src.Type == "oracle") && !holdsPlace(src)
}

func refOf(src storage.Source) SourceRef {
	return SourceRef{ID: src.ID, Name: src.Name, Type: src.Type, VHost: src.VHost}
}

// locateAll resolves every watchable source and groups them by database.
// A source that cannot be resolved becomes an entry of its own carrying the
// error; its database is unknown, so it is keyed by the source.
func (w *Watcher) locateAll(ctx context.Context, st Store) ([]Located, []*group, []Entry) {
	sources, _, err := st.ListSources(ctx, storage.CommonFilter{})
	if err != nil {
		return nil, nil, nil
	}
	var (
		located []Located
		failed  []Entry
		order   []*group
	)
	byKey := map[string]*group{}
	for _, src := range sources {
		engine, ok := watchable(src)
		if !ok || pollsOnly(src) {
			continue
		}
		driver, conn, err := w.deps.Locate(ctx, src)
		if err != nil {
			failed = append(failed, Entry{Key: "source:" + src.ID, Engine: engine, Sources: []SourceRef{refOf(src)},
				Error: "Hermod could not build this source's connection: " + err.Error(), CheckedAt: w.deps.Now().UTC()})
			continue
		}
		l := Located{Source: src, Driver: driver, ConnStr: conn}
		located = append(located, l)
		t := TargetOf(driver, conn)
		g := byKey[t.Key]
		if g == nil {
			g = &group{target: t, engine: engine, first: l}
			byKey[t.Key] = g
			order = append(order, g)
		}
		g.sources = append(g.sources, refOf(src))
	}
	return located, order, failed
}

func (w *Watcher) checkGroup(ctx context.Context, g *group, located []Located, workflows []storage.Workflow, th Thresholds) Entry {
	w.mu.RLock()
	since := maps1(w.since[g.target.Key])
	w.mu.RUnlock()
	in := Input{Owners: OwnersOf(g.target, located, workflows), Thresholds: th, InactiveSince: since, Now: w.deps.Now()}
	e := Entry{Key: g.target.Key, Engine: g.engine, Sources: g.sources, CheckedAt: in.Now.UTC()}
	r, err := w.deps.Check(ctx, g.first.Driver, g.first.ConnStr, in)
	if err != nil {
		e.Error = err.Error()
		w.store1(e)
		return e
	}
	e.Report = &r
	w.remember(g.target.Key, r, in.Now)
	w.store1(e)
	return e
}

func maps1(m map[string]time.Time) map[string]time.Time {
	out := make(map[string]time.Time, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// remember keeps, per slot, when it was first seen not being read.
func (w *Watcher) remember(key string, r Report, now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	prev := w.since[key]
	next := map[string]time.Time{}
	for _, h := range r.Holders {
		if h.Kind != KindLogicalSlot && h.Kind != KindPhysicalSlot {
			continue
		}
		if h.State != StateIdle && h.State != StateUnread {
			continue
		}
		if t, ok := prev[h.Name]; ok {
			next[h.Name] = t
		} else {
			next[h.Name] = now
		}
	}
	w.since[key] = next
}

func (w *Watcher) store1(e Entry) {
	w.mu.Lock()
	w.latest[e.Key] = e
	w.mu.Unlock()
}

func (w *Watcher) forgetExcept(keep map[string]bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for k := range w.latest {
		if !keep[k] {
			delete(w.latest, k)
			delete(w.since, k)
		}
	}
}

func (w *Watcher) forgetAll() { w.forgetExcept(nil) }

// Latest is the last check of every database at least one visible source
// is on, with only the visible sources named; worst first.
func (w *Watcher) Latest(visible func(vhost string) bool) []Entry {
	w.mu.RLock()
	defer w.mu.RUnlock()
	var out []Entry
	for _, e := range w.latest {
		var refs []SourceRef
		for _, s := range e.Sources {
			if visible(s.VHost) {
				refs = append(refs, s)
			}
		}
		if len(refs) == 0 {
			continue
		}
		e.Sources = refs
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b Entry) int {
		if d := entryRank(b) - entryRank(a); d != 0 {
			return d
		}
		return cmp.Compare(a.Sources[0].Name, b.Sources[0].Name)
	})
	return out
}

func entryRank(e Entry) int {
	if e.Report == nil {
		return 0
	}
	return e.Report.Worst().rank()
}

// CheckSource checks the database src is on now, for the Diagnosis tab,
// and keeps the result as that database's latest. It sends no alert: the
// next scheduled check does, so a person looking does not also get paged.
func (w *Watcher) CheckSource(ctx context.Context, src storage.Source) (Entry, error) {
	st := w.store()
	if st == nil {
		return Entry{}, errors.New("storage is not ready")
	}
	if _, ok := watchable(src); !ok {
		return Entry{}, ErrUnsupported
	}
	if pollsOnly(src) {
		engine, _ := watchable(src)
		at := w.deps.Now().UTC()
		return Entry{Key: "source:" + src.ID, Engine: engine, Sources: []SourceRef{refOf(src)}, CheckedAt: at,
			Report: &Report{Engine: engine, Holders: []Holder{}, CheckedAt: at,
				Notes: []string{"this source polls its tables and does not read the change log, so it has no place there to lose"}}}, nil
	}
	driver, conn, err := w.deps.Locate(ctx, src)
	if err != nil {
		return Entry{}, err
	}
	located, groups, _ := w.locateAll(ctx, st)
	t := TargetOf(driver, conn)
	g := &group{target: t, first: Located{Source: src, Driver: driver, ConnStr: conn}}
	g.engine, _ = watchable(src)
	for _, candidate := range groups {
		if candidate.target.Key == t.Key {
			g.sources = candidate.sources
		}
	}
	if len(g.sources) == 0 {
		g.sources = []SourceRef{refOf(src)}
	}
	workflows, _, _ := st.ListWorkflows(ctx, storage.CommonFilter{})
	e := w.checkGroup(ctx, g, located, workflows, LoadSettings(ctx, st).Thresholds())
	if e.Error != "" {
		return e, errors.New(e.Error)
	}
	return e, nil
}

// alertChanges sends one alert per holder when it starts alerting or gets
// worse, and one when it stops.
func (w *Watcher) alertChanges(ctx context.Context, e Entry) {
	if e.Report == nil || w.deps.Alert == nil {
		return
	}
	label := databaseLabel(e)
	current := map[string]Holder{}
	for _, h := range e.Report.Alerts() {
		current[e.Key+"\x00"+h.Name] = h
	}
	lost := map[string]Holder{}
	for _, h := range e.Report.Holders {
		if h.Kind == KindFlowPlace && h.State == StateLost {
			lost[e.Key+"\x00"+h.Name] = h
		}
	}
	type send struct{ level, title, message string }
	var out []send
	w.mu.Lock()
	for id, h := range current {
		if prev, ok := w.alerted[id]; ok && prev.rank() >= h.Status.rank() {
			continue
		}
		w.alerted[id] = h.Status
		level := "WARN"
		if h.Status == StatusErr {
			level = "ERROR"
		}
		out = append(out, send{level, Headline(label, h), w.alertBody(ctx, e, h)})
	}
	for id := range w.alerted {
		key, name, _ := strings.Cut(id, "\x00")
		if key != e.Key {
			continue
		}
		if _, still := current[id]; !still && e.Report.judged(name) {
			delete(w.alerted, id)
			if h, gone := lost[id]; gone {
				out = append(out, send{"ERROR", Headline(label, h), w.alertBody(ctx, e, h)})
				continue
			}
			out = append(out, send{"INFO", fmt.Sprintf("%s: %s is no longer a problem", label, name), "Cleared at " + w.deps.Now().UTC().Format("15:04 MST") + "."})
		}
	}
	w.mu.Unlock()
	for _, s := range out {
		w.deps.Alert(ctx, s.level, s.title, s.message)
	}
}

func databaseLabel(e Entry) string {
	names := make([]string, 0, len(e.Sources))
	for _, s := range e.Sources {
		names = append(names, s.Name)
	}
	if len(names) == 0 {
		return "A source database"
	}
	if len(names) > 2 {
		return fmt.Sprintf("%s (and %d more sources)", names[0], len(names)-1)
	}
	return strings.Join(names, " / ")
}

// Headline is the one line that names a problem: an alert's title, and the
// row on Home.
func Headline(label string, h Holder) string {
	switch {
	case h.Kind == KindFlowPlace:
		return placeHeadline(h)
	case h.Kind == KindCaptureJob && h.State == StateStopped:
		return label + ": the SQL Server capture job is not running"
	case h.State == StateFilling:
		return fmt.Sprintf("%s: the Oracle archive area is %d%% full", label, percentOf(h.HeldBytes, h.LimitBytes))
	case h.State == StateFull:
		return label + ": Oracle cannot write its archived redo"
	case h.State == StateLost:
		return fmt.Sprintf("%s: replication slot %q can no longer be read", label, h.Name)
	case h.State == StateBehind && h.BlockedBy != nil:
		return fmt.Sprintf("%s: an open transaction keeps %s of change log", label, bytesText(max(h.HeldBytes, 0)))
	case h.State == StateBehind:
		return fmt.Sprintf("%s: %q is behind, holding %s of change log", label, h.Name, bytesText(max(h.HeldBytes, 0)))
	case h.HeldBytes > 0:
		return fmt.Sprintf("%s is holding %s of change log nobody reads", label, bytesText(h.HeldBytes))
	default:
		return fmt.Sprintf("%s: %q keeps change log nobody reads", label, h.Name)
	}
}

// placeHeadline names the source alone, not the whole database: only flows
// reading that source are affected.
func placeHeadline(h Holder) string {
	switch {
	case h.State == StateLost:
		return h.Name + ": changes were deleted before they were read"
	case h.LeftSeconds < 0:
		return h.Name + ": changes not read yet may be deleted soon"
	case h.LeftSeconds < 1:
		return h.Name + ": changes not read yet can be deleted at any moment"
	default:
		return h.Name + ": changes not read yet start to be deleted in about " + durationText(time.Duration(h.LeftSeconds*float64(time.Second)))
	}
}

func (w *Watcher) alertBody(ctx context.Context, e Entry, h Holder) string {
	var b strings.Builder
	b.WriteString(h.Reason)
	if h.Fix != "" {
		lead := "To fix it, run this on the database"
		if h.Kind == KindFlowPlace {
			lead = "To keep the change log longer"
		}
		b.WriteString("\n\n" + lead + ":\n" + h.Fix)
	}
	if h.Caution != "" {
		b.WriteString("\n" + h.Caution)
	}
	if link := w.diagnosisLink(ctx, e); link != "" {
		b.WriteString("\n\nOpen the diagnosis: " + link)
	}
	return b.String()
}

func (w *Watcher) diagnosisLink(ctx context.Context, e Entry) string {
	if w.deps.BaseURL == nil || len(e.Sources) == 0 {
		return ""
	}
	base := strings.TrimRight(strings.TrimSpace(w.deps.BaseURL(ctx)), "/")
	if base == "" {
		return ""
	}
	return base + "/sources/" + url.PathEscape(e.Sources[0].ID) + "/edit?tab=diagnosis"
}

// checkDatabase opens a connection of its own for one check and closes it,
// so a database Hermod only watches does not keep a pool open.
func checkDatabase(ctx context.Context, driver, connStr string, in Input) (Report, error) {
	switch engine, _ := EngineFor(driver); engine {
	case EngineMongoDB:
		return runMongo(ctx, connStr, in)
	case EngineMySQL:
		in.binlogCreated = func(ctx context.Context, file string) (time.Time, error) {
			return mysql.BinlogCreated(ctx, connStr, file)
		}
	}
	db, err := openProbe(driver, connStr)
	if err != nil {
		return Report{}, fmt.Errorf("could not reach the database: %w", err)
	}
	defer func() { _ = db.Close() }()
	return Run(ctx, driver, db, in)
}

// openProbe opens a single-connection pool. PostgreSQL connections use the
// pooler-safe exec mode: every query here is a catalog read with no
// parameters, and it then works through PgBouncer too.
func openProbe(driver, connStr string) (*sql.DB, error) {
	var (
		db  *sql.DB
		err error
	)
	if engine, _ := EngineFor(driver); engine == EnginePostgres {
		cfg, _, perr := pgxutil.ParseWireConfig(connStr, "hermod-cdcwatch")
		if perr != nil {
			return nil, perr
		}
		db = stdlib.OpenDB(cfg, pgxutil.ConnOptions(true))
	} else if db, err = sql.Open(driver, connStr); err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(0)
	return db, nil
}
