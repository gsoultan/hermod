// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-mysql-org/go-mysql/canal"
	"github.com/go-mysql-org/go-mysql/mysql"
	"github.com/go-mysql-org/go-mysql/replication"
	"github.com/google/uuid"
	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/guard"
	"github.com/gsoultan/hermod/pkg/comm/message"
	sourcebuf "github.com/gsoultan/hermod/pkg/comm/source"
	"github.com/gsoultan/hermod/pkg/infra/mysqldriver"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// MySQLSource implements the hermod.Source interface for MySQL CDC.
type MySQLSource struct {
	connString string
	useCDC     bool
	db         *sql.DB
	canal      *canal.Canal
	msgChan    chan hermod.Message
	errChan    chan error
	mu         sync.Mutex
	logger     hermod.Logger

	// tables scopes the initial load. Empty means every table in the
	// connected database, which is what DiscoverTables reports.
	tables []string

	// ackedPos is the binlog position of the last acknowledged message, and
	// the only position GetState reports. The engine persists that on every ack
	// (registry_routing.go, statefulSource.Ack), so it decides where a restart
	// comes back to: anything ahead of it is a change the pipeline will never
	// be given again.
	//
	// Before this existed the source implemented none of hermod.Stateful, so
	// canal was started with a zero Position. That is not "start from now": an
	// empty binlog filename makes the server serve the oldest file it still
	// holds, so every start replayed the whole retained history and no restart
	// could resume from what had been delivered.
	ackedPos mysql.Position
	// currentFile is the binlog the reader is on, tracked through OnRotate.
	// The row events themselves carry only an offset (Header.LogPos), which is
	// meaningless without the file it is an offset into.
	currentFile string
	// acceptedGap is the position ("file:pos") a person agreed to continue
	// from after the server purged binlogs the reader had not read yet.
	acceptedGap string
	// server identifies the server the binlog position belongs to, so a
	// position is never followed on another one after a failover.
	server string
	// gtidFrom is where the set in acks.executed becomes true, for a flow
	// that started before GTIDs were kept: the set is the server's own, which
	// already holds changes up to here that are still to be read. Empty once
	// the source has read that far. See readGTIDs.
	gtidFrom mysql.Position

	// done is closed by Close, and is what lets a row handler blocked on a full
	// buffer give up instead of holding the reader open forever.
	done      chan struct{}
	closeOnce sync.Once

	initialLoad bool
	// initialLoadComplete is the source's record of having backfilled. MySQL
	// leaves nothing server-side that could stand in for it the way a
	// PostgreSQL replication slot does, and the binlog position cannot: a
	// backfill moves no binlog position, so a table that was carried across
	// and then never written to would look exactly like one that had never run.
	initialLoadComplete bool
	initialLoadStarted  bool
	// initialLoadPending is a backfill that began and did not finish, as the
	// state records it ("initial_load": "pending"). The resume position was
	// pinned before the backfill read anything, so a restart used to find a
	// position, take the source for resumed, and skip the rest of the
	// backfill for good. Now it runs again.
	initialLoadPending bool
	backfillCancel     context.CancelFunc

	// acks turns acknowledgements into a safe resume position (ack_queue.go);
	// ackGen is the reader it counts for, so a row from a reader that has
	// since been replaced acknowledges nothing. Both guarded by mu.
	acks   ackQueue
	ackGen uint64
}

// binlogSeqKey carries a row's place in its reader's sequence, "gen:seq".
const binlogSeqKey = "binlog_seq"

// SetTables scopes the initial load to the named tables. Without it the
// backfill covers every table DiscoverTables reports.
func (m *MySQLSource) SetTables(tables ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tables = append([]string(nil), tables...)
}

// SetInitialLoad asks for a one-time backfill of the watched tables before the
// binlog is read.
//
// It runs only when the source has no record of having run before, so enabling
// it on a workflow that is already streaming does nothing until that record is
// cleared. See initialLoadComplete for what the record is.
func (m *MySQLSource) SetInitialLoad(enabled bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initialLoad = enabled
}

func NewMySQLSource(connString string, useCDC bool) *MySQLSource {
	return &MySQLSource{
		connString: connString,
		useCDC:     useCDC,
		msgChan:    make(chan hermod.Message, sourcebuf.DefaultSourceBuffer),
		errChan:    make(chan error, 10),
		done:       make(chan struct{}),
	}
}

// errSourceClosed stops the binlog reader when the source is shutting down. It
// travels out through canal, which wraps it, so the shutdown path tests whether
// done is closed rather than trying to unwrap this back out again.
var errSourceClosed = errors.New("mysql source closed")

func (m *MySQLSource) SetLogger(logger hermod.Logger) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logger = logger
}

// reportPanic logs a panic recovered on the binlog reader and hands it to
// Read, which fails this workflow alone. Non-blocking: nothing may be reading.
func (m *MySQLSource) reportPanic(err error) {
	m.log("ERROR", "Recovered a panic in the MySQL source", "error", err, "stack", guard.StackOf(err))
	select {
	case m.errChan <- err:
	default:
	}
}

func (m *MySQLSource) log(level, msg string, keysAndValues ...any) {
	m.mu.Lock()
	logger := m.logger
	m.mu.Unlock()
	logTo(logger, level, msg, keysAndValues...)
}

// logLocked logs while m.mu is already held, as init holds it.
func (m *MySQLSource) logLocked(level, msg string, keysAndValues ...any) {
	logTo(m.logger, level, msg, keysAndValues...)
}

func logTo(logger hermod.Logger, level, msg string, keysAndValues ...any) {
	if logger == nil {
		// Fallback to standard log if no structured logger is set, to ensure timestamps
		if len(keysAndValues) > 0 {
			log.Printf("[%s] %s %v", level, msg, keysAndValues)
		} else {
			log.Printf("[%s] %s", level, msg)
		}
		return
	}

	switch level {
	case "DEBUG":
		logger.Debug(msg, keysAndValues...)
	case "INFO":
		logger.Info(msg, keysAndValues...)
	case "WARN":
		logger.Warn(msg, keysAndValues...)
	case "ERROR":
		logger.Error(msg, keysAndValues...)
	}
}

func (m *MySQLSource) init(ctx context.Context) error {
	m.mu.Lock()
	if m.db != nil && (!m.useCDC || m.canal != nil) {
		m.mu.Unlock()
		return nil
	}
	db := m.db
	m.mu.Unlock()

	// Bounded: the checks below run on pooled connections, and one caught in
	// a network partition never answers. init held m.mu while it waited, so
	// a reader lost to a partition was never replaced and the flow sat
	// silent with changes waiting on the server.
	ctx, cancel := context.WithTimeout(ctx, readerSetupTimeout)
	defer cancel()

	if db == nil {
		newDb, err := sql.Open("mysql", m.connString)
		if err != nil {
			return fmt.Errorf("failed to connect to mysql: %w", err)
		}
		if err := newDb.PingContext(ctx); err != nil {
			newDb.Close()
			return err
		}
		m.mu.Lock()
		if m.db == nil {
			m.db = newDb
		} else {
			// Another goroutine won the race; close the handle we opened rather
			// than leaking it.
			newDb.Close()
		}
		m.mu.Unlock()
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.useCDC && m.canal == nil {
		cfg, err := mysqldriver.ParseConfig(m.connString)
		if err != nil {
			return fmt.Errorf("failed to parse mysql dsn: %w", err)
		}

		canalCfg := canal.NewDefaultConfig()
		canalCfg.Addr = cfg.Address
		canalCfg.User = cfg.User
		canalCfg.Password = cfg.Password
		canalCfg.Dump.ExecutionPath = "" // Disable mysqldump for now
		// Hermod reconnects, not canal. canal's own retry reconnected to
		// whatever server now answered at the address and went on from the
		// same file and offset, so a failover behind one address read another
		// server's binlog as if it were this one, and a binlog purged during
		// the outage failed only inside canal. Ending the reader instead
		// brings the next Read back through init, which checks both.
		canalCfg.DisableRetrySync = true
		// A partition leaves the connection open and silent. The server sends
		// a heartbeat every HeartbeatPeriod while the binlog is idle, so a
		// read that waits ReadTimeout for anything has lost the server.
		canalCfg.HeartbeatPeriod = binlogHeartbeat
		canalCfg.ReadTimeout = binlogReadTimeout

		// A resumed reader whose binlog was purged fails with error 1236,
		// which looks like an outage and is retried forever, and one on
		// another server reads unrelated changes. Say what it is instead,
		// until a person chooses to re-read or accept the gap.
		start, err := m.startPoint(ctx)
		if err != nil {
			return err
		}

		c, err := canal.NewCanal(canalCfg)
		if err != nil {
			return fmt.Errorf("failed to create canal: %w", err)
		}
		// Closing canal reports back through the handler, which takes m.mu.
		defer func() {
			if m.canal != c {
				go c.Close()
			}
		}()

		m.ackGen++
		m.acks.reset()
		c.SetEventHandler(&mysqlEventHandler{source: m, gen: m.ackGen})

		// Never the zero Position: canal passes it straight through as an
		// empty binlog filename, which the server answers with the oldest
		// file it still holds.
		if m.ackedPos.Name == "" && !start.resumed {
			pos, err := c.GetMasterPos()
			if err != nil {
				return fmt.Errorf("failed to read the current binlog position, which is where "+
					"a first run has to start: %w", err)
			}

			// Record it as the resume floor straight away, rather than waiting
			// for the first acknowledged change. Everything strictly before
			// this point has been handled — either carried across by the
			// backfill about to run, or deliberately skipped because a source
			// with no state starts from now — so it is a true watermark, and
			// it is the only one that exists until a change is acknowledged.
			//
			// Without it there is a window with no persisted position at all:
			// a source that backfilled a quiet table and was then restarted
			// would call GetMasterPos again and silently skip everything
			// written while it was down.
			m.ackedPos = pos
		}
		if start.learn {
			// The server's set was read before this position, so the set holds
			// nothing later than it.
			upTo, err := c.GetMasterPos()
			if err != nil {
				return fmt.Errorf("failed to read the current binlog position: %w", err)
			}
			m.gtidFrom = upTo
		}
		// Only now that nothing above can fail: a set kept from a start that
		// did not happen would count changes as read that never were.
		m.acks.executed = start.executed
		m.canal = c
		from, set, resumed := m.ackedPos, start.set, start.resumed
		m.currentFile = from.Name

		wantBackfill := m.initialLoad && !m.initialLoadStarted && !m.initialLoadComplete &&
			(!resumed || m.initialLoadPending)
		if wantBackfill {
			m.initialLoadStarted = true
		}
		backfillCtx, cancel := context.WithCancel(context.Background())
		m.backfillCancel = cancel

		go func() {
			// A panic here — in the backfill or in the binlog event handler,
			// which canal runs on this goroutine — would otherwise end the
			// process and every workflow on it.
			defer guard.Recover("mysql binlog reader", m.reportPanic)
			// The backfill runs before the binlog reader and on the same
			// goroutine, so the rows already in the tables reach the pipeline
			// ahead of any change to them. The position was taken before the
			// backfill began, so a write made while it runs is at or after
			// `start` and is replayed by the reader rather than lost between
			// the two. Where the two overlap the row arrives twice, which
			// sink-side idempotency collapses.
			//
			// It cannot run inline here: it delivers into the same channel
			// Read drains, so a table larger than the buffer would block until
			// Read emptied it, and Read is what this goroutine is feeding.
			if wantBackfill {
				m.runInitialLoad(backfillCtx)
			}
			if backfillCtx.Err() != nil {
				return
			}
			m.log("INFO", "Starting binlog reader", "file", from.Name, "position", from.Pos,
				"gtids", gtidText(set), "resumed", resumed)
			// c, not m.canal: the field is read from other goroutines and there
			// is no reason to reach for it when the value is already in hand.
			if err := runCanal(c, from, set); err != nil {
				select {
				case <-m.done:
					// Shutting down. The reader stopping is what was asked for,
					// not a failure to report.
				default:
					m.log("ERROR", "canal run failed", "error", err)
					// The next Read builds a new reader through init, which
					// checks the server is the same one and the binlog is still
					// there before going on from the acknowledged position.
					m.retireReader(c)
					// Non-blocking: nothing may be reading by now, and a
					// blocked send here would strand this goroutine for the
					// life of the process.
					select {
					case m.errChan <- err:
					default:
					}
				}
			}
		}()
	}

	return nil
}

// startAt is where a reader begins.
type startAt struct {
	// set is the GTIDs already read, when the reader follows them; nil to
	// start from the acknowledged file and offset.
	set *mysql.MysqlGTIDSet
	// executed is what acks.executed starts from: nil when the server is not
	// followed by GTID.
	executed *mysql.MysqlGTIDSet
	// resumed is false for a source that starts from now.
	resumed bool
	// learn is true when the source reads by file and offset until it knows
	// its GTIDs: see gtidFrom.
	learn bool
}

// startPoint decides where to read from on the server now answering, or
// returns the gap that keeps it from going on. The caller holds m.mu.
func (m *MySQLSource) startPoint(ctx context.Context) (startAt, error) {
	now, err := serverIdentity(ctx, m.db)
	if err != nil {
		return startAt{}, fmt.Errorf("failed to read which MySQL server this is: %w", err)
	}
	srv, err := readGTIDServer(ctx, m.db, now)
	if err != nil {
		return startAt{}, fmt.Errorf("failed to read the server's GTIDs: %w", err)
	}
	set, err := m.resumeByGTID(ctx, srv)
	if err != nil {
		return startAt{}, err
	}
	if set != nil {
		m.server = now
		return startAt{set: cloneGTIDs(set), executed: set, resumed: true}, nil
	}

	if err := m.followServer(now); err != nil {
		return startAt{}, err
	}
	m.server = now
	resumed := m.ackedPos.Name != ""
	if resumed {
		oldest, err := oldestBinlog(ctx, m.db)
		if err != nil {
			return startAt{}, fmt.Errorf("failed to list the binary logs the server keeps: %w", err)
		}
		from, missing := binlogResume(m.ackedPos, oldest, m.acceptedGap)
		if missing {
			return startAt{}, binlogGap(m.ackedPos, oldest)
		}
		m.ackedPos = from
	}
	m.acks.executed, m.gtidFrom = nil, mysql.Position{}
	if srv == nil {
		return startAt{resumed: resumed}, nil
	}
	// A first run reads by GTID at once. A server that has committed nothing
	// has an empty set, which canal takes for no set at all.
	if !resumed && !noGTIDs(srv.executed) {
		return startAt{set: cloneGTIDs(srv.executed), executed: srv.executed}, nil
	}
	return startAt{executed: srv.executed, resumed: resumed, learn: true}, nil
}

// runCanal reads the binlog until the reader stops.
func runCanal(c *canal.Canal, from mysql.Position, set *mysql.MysqlGTIDSet) error {
	if set != nil {
		return c.StartFromGTID(set)
	}
	return c.RunFrom(from)
}

func gtidText(set *mysql.MysqlGTIDSet) string {
	if set == nil {
		return ""
	}
	return set.String()
}

// runInitialLoad carries across the rows already in the watched tables.
//
// A failure is logged rather than returned: the binlog position is already
// pinned by this point and the reader is about to start from it, so refusing to
// stream would strand a working reader to no purpose. What is lost is the
// pre-existing rows, which is what the log says. The completion record is not
// written in that case, so the next restart tries again rather than quietly
// settling for a partial copy.
func (m *MySQLSource) runInitialLoad(ctx context.Context) {
	m.mu.Lock()
	tables := append([]string(nil), m.tables...)
	m.mu.Unlock()

	if len(tables) == 0 {
		discovered, err := m.DiscoverTables(ctx)
		if err != nil {
			m.log("ERROR", "Initial load could not discover tables; rows already in the "+
				"source will not be carried across", "error", err.Error())
			return
		}
		tables = discovered
	}

	m.log("INFO", "Initial load starting", "tables", strings.Join(tables, ","))
	failed := 0
	for _, table := range tables {
		if ctx.Err() != nil {
			return
		}
		if err := m.snapshotTable(ctx, table); err != nil {
			failed++
			m.log("ERROR", "Initial load failed for a table; its existing rows were not "+
				"carried across, though later changes to it will still stream",
				"table", table, "error", err.Error())
		}
	}
	if failed > 0 {
		m.log("WARN", "Initial load finished with failures; it will run again on the next "+
			"restart because no completion was recorded", "tables_failed", failed)
		return
	}

	m.mu.Lock()
	m.initialLoadComplete = true
	m.mu.Unlock()
	m.log("INFO", "Initial load complete; reading the binlog from the pinned position")
}

type mysqlEventHandler struct {
	canal.DummyEventHandler
	source *MySQLSource
	gen    uint64
	// opened is set by a transaction's GTID event and cleared by the next
	// synced position. Only the reader's goroutine touches it: canal.Close
	// calls OnPosSynced from another one, which returns before reaching this.
	opened bool
	// tx is the transaction being read. Only the reader's goroutine touches it.
	tx gtid
}

// OnGTID marks the start of a transaction: the next statement canal reports
// as synced is its BEGIN. It also ends the one before, if nothing else did:
// canal does not report a statement it cannot parse, and any other query may
// be a SAVEPOINT with more of the transaction after it.
func (h *mysqlEventHandler) OnGTID(_ *replication.EventHeader, e mysql.BinlogGTIDEvent) error {
	h.opened = true
	m := h.source
	m.mu.Lock()
	defer m.mu.Unlock()
	h.finishTx()
	if ev, ok := e.(*replication.GTIDEvent); ok && ev.GNO != 0 {
		if sid, err := uuid.FromBytes(ev.SID); err == nil {
			h.tx = gtid{sid: sid, gno: ev.GNO}
		}
	}
	if safe, ok := m.acks.advance(); ok {
		m.moveAcked(safe)
	}
	return nil
}

// finishTx records that the transaction being read is over. Callers hold mu.
func (h *mysqlEventHandler) finishTx() {
	if h.gen == h.source.ackGen {
		h.source.acks.finished(h.tx)
	}
	h.tx = gtid{}
}

// endsTx reports whether an event can only follow a whole transaction.
func endsTx(header *replication.EventHeader) bool {
	return header != nil && (header.EventType == replication.XID_EVENT || header.EventType == replication.ROTATE_EVENT)
}

// beginOfTransaction reports whether a synced position is the BEGIN that
// follows a GTID event. canal reports any parsed query as synced, BEGIN
// included, but resuming there starts inside the transaction, past its GTID.
// A DDL after a GTID is a statement of its own and is forced.
func (h *mysqlEventHandler) beginOfTransaction(header *replication.EventHeader, force bool) bool {
	opened := h.opened
	h.opened = false
	return opened && !force && header.EventType == replication.QUERY_EVENT
}

// Hermod's binlog reader settings: see init.
const (
	binlogHeartbeat   = 10 * time.Second
	binlogReadTimeout = 45 * time.Second
	// readerSetupTimeout bounds making a reader: the ping, the failover and
	// purge checks.
	readerSetupTimeout = 45 * time.Second
)

// retireReader drops a reader that stopped, so the next Read makes another.
func (m *MySQLSource) retireReader(c *canal.Canal) {
	m.mu.Lock()
	if m.canal == c {
		m.canal = nil
		m.initialLoadStarted = false
	}
	m.mu.Unlock()
	c.Close()
}

// OnPosSynced records a position a reader may resume from: a commit, a
// rotation or a statement, never the middle of a transaction.
//
// A call with no header is canal.Close repeating the last position the reader
// reached, from the closing goroutine and without waiting for the reader. The
// reader has already reported that position if it is a resume point; if it has
// not, it is the BEGIN of an open transaction. Either way there is nothing to
// record, and the reader's own state is not this goroutine's to touch.
func (h *mysqlEventHandler) OnPosSynced(header *replication.EventHeader, pos mysql.Position, _ mysql.GTIDSet, force bool) error {
	if header == nil {
		return nil
	}
	if h.beginOfTransaction(header, force) {
		return nil
	}
	m := h.source
	m.mu.Lock()
	defer m.mu.Unlock()
	if h.gen != m.ackGen {
		return nil
	}
	if endsTx(header) {
		h.finishTx()
	}
	m.acks.synced(pos)
	if safe, ok := m.acks.advance(); ok {
		m.moveAcked(safe)
	}
	return nil
}

// moveAcked moves the resume position forward, never back. Callers hold mu.
func (m *MySQLSource) moveAcked(pos mysql.Position) {
	if m.ackedPos.Name == "" || pos.Compare(m.ackedPos) > 0 {
		m.ackedPos = pos
	}
}

// mysqlActionToOperation maps a binlog action onto Hermod's vocabulary. A sink
// distinguishes an insert from a delete by this alone, so an unrecognised
// action must not quietly become a create.
func mysqlActionToOperation(action string) hermod.Operation {
	switch action {
	case canal.InsertAction:
		return hermod.OpCreate
	case canal.UpdateAction:
		return hermod.OpUpdate
	case canal.DeleteAction:
		return hermod.OpDelete
	default:
		return hermod.Operation(action)
	}
}

func (h *mysqlEventHandler) OnRow(e *canal.RowsEvent) error {
	action := e.Action
	var rows [][]any
	if action == canal.UpdateAction {
		// For update, e.Rows contains [before, after, before, after, ...]
		for i := 1; i < len(e.Rows); i += 2 {
			rows = append(rows, e.Rows[i])
		}
	} else {
		rows = e.Rows
	}

	for _, row := range rows {
		msg := message.AcquireMessage()
		data := binlogRowToData(e.Table.Columns, row)

		msg.SetData("_action", action)
		msg.SetData("_table", e.Table.Name)
		msg.SetData("_schema", e.Table.Schema)
		for k, v := range data {
			msg.SetData(k, v)
		}

		// The fields the rest of the pipeline actually routes on.
		//
		// This path set _table and _schema as *data* and stopped there, so
		// Table(), Schema(), Operation() and After() were all empty on every
		// MySQL CDC message. A SQL sink takes its target table from the message
		// when its own config does not pin one, and decides insert against
		// delete from the operation, so binlog changes arrived at sinks with no
		// table, no operation and no after-image. The snapshot path a few
		// hundred lines below always set them; only CDC did not.
		msg.SetTable(e.Table.Name)
		msg.SetSchema(e.Table.Schema)
		msg.SetOperation(mysqlActionToOperation(action))
		// Every other source stamps this, and the snapshot path below does too;
		// only CDC did not, so a routing or audit rule keyed on it saw nothing.
		msg.SetMetadata("source", "mysql")

		// Where this row came from, so acknowledging it can move the resume
		// position. Header.LogPos is the offset *after* the event, which is
		// exactly where a restart should pick up.
		if e.Header != nil {
			h.source.mu.Lock()
			file := h.source.currentFile
			seq := uint64(0)
			if h.gen == h.source.ackGen {
				seq = h.source.acks.emit()
			}
			h.source.mu.Unlock()
			if file != "" {
				msg.SetMetadata("binlog_file", file)
				msg.SetMetadata("binlog_pos", strconv.FormatUint(uint64(e.Header.LogPos), 10))
			}
			msg.SetMetadata(binlogSeqKey, strconv.FormatUint(h.gen, 10)+":"+strconv.FormatUint(seq, 10))
		}
		if afterJSON, err := json.Marshal(data); err == nil {
			msg.SetAfter(afterJSON)
		} else {
			h.source.log("ERROR", "cannot encode row image",
				"schema", e.Table.Schema, "table", e.Table.Name, "error", err)
		}

		// Set a stable ID if possible (e.g. from PK)
		if len(e.Table.PKColumns) > 0 {
			pkVal := row[e.Table.PKColumns[0]]
			msg.SetID(fmt.Sprintf("%s:%s:%v", e.Table.Schema, e.Table.Name, pkVal))
		}

		// Wait for room rather than discarding what does not fit.
		//
		// This used to release the message when the buffer was full, which is a
		// silent delete: no error, no log, no metric, and the binlog position
		// moves on regardless. Any burst larger than the buffer lost its tail,
		// and the resume position made the loss permanent — the dropped rows
		// were never acknowledged, but the rows after them were, so the
		// watermark advanced straight past them.
		//
		// Blocking here stops the binlog reader, which is the correct
		// backpressure: MySQL keeps the binlog until we catch up, exactly as
		// PostgreSQL retains WAL behind a replication slot. It carries the same
		// hazard, too — a consumer stalled for longer than the server's
		// binlog_expire_logs_seconds will find its position purged — and that is
		// a visible, recoverable failure rather than a quiet one.
		select {
		case h.source.msgChan <- msg:
		case <-h.source.done:
			// Closing. Drop what cannot be delivered and stop the reader; the
			// position was never acknowledged, so these rows come back.
			message.ReleaseMessage(msg)
			return errSourceClosed
		}
	}
	return nil
}

// OnRotate records the binlog file the reader has moved onto. Row events carry
// only an offset, so without this the acknowledged position would name the
// wrong file the moment the server rotated and a restart would resume at an
// arbitrary point in it.
func (h *mysqlEventHandler) OnRotate(header *replication.EventHeader, e *replication.RotateEvent) error {
	h.source.mu.Lock()
	h.source.currentFile = string(e.NextLogName)
	h.source.mu.Unlock()
	return nil
}

func (h *mysqlEventHandler) String() string {
	return "mysqlEventHandler"
}

func (m *MySQLSource) Read(ctx context.Context) (hermod.Message, error) {
	// Under the lock: Close clears both of these from another goroutine, and a
	// reader is normally still in flight when it does. The race detector never
	// saw it because the only test that drives this path is integration-tagged
	// and CI runs that job without -race.
	m.mu.Lock()
	needInit := m.db == nil || (m.useCDC && m.canal == nil)
	m.mu.Unlock()
	if needInit {
		if err := m.init(ctx); err != nil {
			return nil, err
		}
	}

	if !m.useCDC {
		<-ctx.Done()
		return nil, ctx.Err()
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case msg := <-m.msgChan:
		return msg, nil
	case err := <-m.errChan:
		return nil, err
	}
}

// Ack moves the position a restart resumes from.
//
// Snapshot messages carry no binlog position and move nothing — they did not
// come from the binlog. What records a finished backfill is initialLoadComplete,
// which GetState reports separately.
//
// The position only ever moves forward, matching the PostgreSQL source's
// handling of the LSN: out-of-order acks cannot drag it backwards.
func (m *MySQLSource) Ack(ctx context.Context, msg hermod.Message) error {
	if msg == nil {
		return nil
	}
	gen, seq, ok := parseBinlogSeq(msg.Metadata()[binlogSeqKey])
	if !ok {
		// A snapshot row, or one from before this was recorded: it moves
		// nothing, and acking still succeeds.
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if gen != m.ackGen {
		return nil // from a reader since replaced; the new one replays it
	}
	if pos, ok := m.acks.ack(seq); ok {
		m.moveAcked(pos)
	}
	return nil
}

func parseBinlogSeq(raw string) (gen, seq uint64, ok bool) {
	g, s, found := strings.Cut(raw, ":")
	if !found {
		return 0, 0, false
	}
	gen, err1 := strconv.ParseUint(g, 10, 64)
	seq, err2 := strconv.ParseUint(s, 10, 64)
	return gen, seq, err1 == nil && err2 == nil
}

func (m *MySQLSource) GetState() map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	read := m.readGTIDs()
	if m.ackedPos.Name == "" && noGTIDs(read) && !m.initialLoadComplete && !m.initialLoadStarted {
		return nil
	}
	state := make(map[string]string, 5)
	if m.ackedPos.Name != "" {
		state["binlog_file"] = m.ackedPos.Name
		state["binlog_pos"] = strconv.FormatUint(uint64(m.ackedPos.Pos), 10)
	}
	// Absent when unknown, never empty: an empty set says nothing was read.
	if !noGTIDs(read) {
		state[gtidSetKey] = read.String()
	}
	// Reported separately from the position because it has to survive the case
	// where there is none: a backfill moves no binlog position, so without this
	// a table that was carried across and then never written to would be
	// backfilled again on every restart.
	switch {
	case m.initialLoadComplete:
		state["initial_load"] = "done"
	case m.initialLoadStarted || m.initialLoadPending:
		state["initial_load"] = "pending"
	}
	if m.server != "" {
		state["server"] = m.server
	}
	return state
}

func (m *MySQLSource) SetState(state map[string]string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if file := state["binlog_file"]; file != "" {
		if pos, err := strconv.ParseUint(state["binlog_pos"], 10, 32); err == nil {
			m.ackedPos = mysql.Position{Name: file, Pos: uint32(pos)}
		}
	}
	switch state["initial_load"] {
	case "done":
		m.initialLoadComplete = true
	case "pending":
		m.initialLoadPending = true
	}
	m.server = state["server"]
	if raw := state[gtidSetKey]; raw != "" {
		if set, err := parseGTIDs(raw); err == nil {
			m.acks.executed, m.gtidFrom = set, mysql.Position{}
		}
	}
}

func (m *MySQLSource) IsReady(ctx context.Context) error {
	if err := m.Ping(ctx); err != nil {
		return fmt.Errorf("mysql connection failed: %w", err)
	}

	if !m.useCDC {
		return nil
	}

	m.mu.Lock()
	db := m.db
	m.mu.Unlock()

	var err error
	if db == nil {
		db, err = sql.Open("mysql", m.connString)
		if err != nil {
			return fmt.Errorf("failed to open mysql connection for readiness check: %w", err)
		}
		defer db.Close()
	}

	// SHOW VARIABLES returns (Variable_name, Value); the name goes here.
	var name string

	// Check for binlog_format = ROW
	var binlogFormat string
	err = db.QueryRowContext(ctx, "SHOW VARIABLES LIKE 'binlog_format'").Scan(&name, &binlogFormat)
	if err != nil {
		return fmt.Errorf("failed to check mysql 'binlog_format': %w", err)
	}
	if binlogFormat != "ROW" {
		return fmt.Errorf("mysql 'binlog_format' must be 'ROW' for CDC (currently '%s'). Run 'SET GLOBAL binlog_format = ROW'", binlogFormat)
	}

	// Check for log_bin = ON
	var logBin string
	err = db.QueryRowContext(ctx, "SHOW VARIABLES LIKE 'log_bin'").Scan(&name, &logBin)
	if err != nil {
		return fmt.Errorf("failed to check mysql 'log_bin': %w", err)
	}
	if logBin != "ON" {
		return errors.New("mysql 'log_bin' must be 'ON' for CDC. Please enable binary logging in your MySQL configuration")
	}

	// Check for binlog_row_image = FULL (recommended)
	var binlogRowImage string
	err = db.QueryRowContext(ctx, "SHOW VARIABLES LIKE 'binlog_row_image'").Scan(&name, &binlogRowImage)
	if err == nil && binlogRowImage != "FULL" {
		m.log("WARN", "mysql 'binlog_row_image' is not 'FULL' (currently '%s'). It is recommended to set it to 'FULL' to ensure all column values are present in events", binlogRowImage)
	}

	return nil
}

func (m *MySQLSource) Ping(ctx context.Context) error {
	m.mu.Lock()
	db := m.db
	m.mu.Unlock()

	if db == nil {
		// Just connect and ping, don't trigger anything else if m.init was heavier
		// In this case m.init is already light, but we should be consistent
		db, err := sql.Open("mysql", m.connString)
		if err != nil {
			return fmt.Errorf("failed to open mysql connection for ping: %w", err)
		}
		defer db.Close()
		return db.PingContext(ctx)
	}
	return db.PingContext(ctx)
}

func (m *MySQLSource) Close() error {
	m.log("INFO", "Closing MySQLSource")

	// Before the lock: a row handler parked on a full buffer holds the binlog
	// reader, and canal.Close waits for that reader to stop. Releasing it first
	// is what keeps Close from waiting on a goroutine that is waiting on a
	// consumer that has already gone away.
	m.closeOnce.Do(func() { close(m.done) })

	m.mu.Lock()
	// Stop the backfill before the handle it reads through is closed, so a
	// cancelled source does not leave a goroutine scanning tables.
	if m.backfillCancel != nil {
		m.backfillCancel()
		m.backfillCancel = nil
	}
	c := m.canal
	m.mu.Unlock()

	// Outside the lock: the reader may be in a handler that waits for m.mu,
	// and canal.Close calls back into the same handler.
	if c != nil {
		c.Close()
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.db != nil {
		err := m.db.Close()
		m.db = nil
		return err
	}
	return nil
}

func (m *MySQLSource) DiscoverDatabases(ctx context.Context) ([]string, error) {
	m.mu.Lock()
	db := m.db
	m.mu.Unlock()
	if db == nil {
		if err := m.init(ctx); err != nil {
			return nil, err
		}
		m.mu.Lock()
		db = m.db
		m.mu.Unlock()
	}

	rows, err := db.QueryContext(ctx, "SHOW DATABASES")
	if err != nil {
		return nil, fmt.Errorf("failed to query databases: %w", err)
	}
	defer rows.Close()

	var databases []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		databases = append(databases, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return databases, nil
}

func (m *MySQLSource) DiscoverTables(ctx context.Context) ([]string, error) {
	m.mu.Lock()
	db := m.db
	m.mu.Unlock()
	if db == nil {
		if err := m.init(ctx); err != nil {
			return nil, err
		}
		m.mu.Lock()
		db = m.db
		m.mu.Unlock()
	}

	rows, err := db.QueryContext(ctx, "SHOW TABLES")
	if err != nil {
		return nil, fmt.Errorf("failed to query tables: %w", err)
	}
	defer rows.Close()

	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return tables, nil
}

func (m *MySQLSource) DiscoverColumns(ctx context.Context, table string) ([]hermod.ColumnInfo, error) {
	m.mu.Lock()
	db := m.db
	m.mu.Unlock()
	if db == nil {
		if err := m.init(ctx); err != nil {
			return nil, err
		}
		m.mu.Lock()
		db = m.db
		m.mu.Unlock()
	}

	query := `
		SELECT COLUMN_NAME, DATA_TYPE, COALESCE(IS_NULLABLE = 'YES', 0), 
		       COALESCE(COLUMN_KEY = 'PRI', 0), COALESCE(EXTRA = 'auto_increment', 0), COLUMN_DEFAULT 
		FROM INFORMATION_SCHEMA.COLUMNS 
		WHERE TABLE_NAME = ? AND TABLE_SCHEMA = DATABASE() 
		ORDER BY ORDINAL_POSITION`

	rows, err := db.QueryContext(ctx, query, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var columns []hermod.ColumnInfo
	for rows.Next() {
		var col hermod.ColumnInfo
		var def *string
		if err := rows.Scan(&col.Name, &col.Type, &col.IsNullable, &col.IsPK, &col.IsIdentity, &def); err != nil {
			return nil, err
		}
		if def != nil {
			col.Default = *def
		}
		columns = append(columns, col)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return columns, nil
}

func (m *MySQLSource) Sample(ctx context.Context, table string) (hermod.Message, error) {
	m.mu.Lock()
	db := m.db
	m.mu.Unlock()
	if db == nil {
		if err := m.init(ctx); err != nil {
			return nil, err
		}
		m.mu.Lock()
		db = m.db
		m.mu.Unlock()
	}

	quoted, err := sqlutil.QuoteIdent("mysql", table)
	if err != nil {
		return nil, fmt.Errorf("invalid table name: %w", err)
	}
	rows, err := db.QueryContext(ctx, fmt.Sprintf("SELECT * FROM %s LIMIT 1", quoted))
	if err != nil {
		return nil, fmt.Errorf("failed to query sample record: %w", err)
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, fmt.Errorf("no records found in table %s", table)
	}

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	columns := make([]any, len(cols))
	columnPointers := make([]any, len(cols))
	for i := range columns {
		columnPointers[i] = &columns[i]
	}

	if err := rows.Scan(columnPointers...); err != nil {
		return nil, err
	}

	record := sqlutil.RecordFromValues(cols, sqlutil.ColumnTypeNames(rows), columns)

	afterJSON, _ := json.Marshal(message.SanitizeMap(record))

	msg := message.AcquireMessage()
	msg.SetID(fmt.Sprintf("sample-%s-%d", table, time.Now().Unix()))
	msg.SetOperation(hermod.OpSnapshot)
	msg.SetTable(table)
	msg.SetAfter(afterJSON)
	msg.SetMetadata("source", "mysql")
	msg.SetMetadata("sample", "true")

	return msg, nil
}

func (m *MySQLSource) Snapshot(ctx context.Context, tables ...string) error {
	if err := m.init(ctx); err != nil {
		return err
	}

	targetTables := tables
	if len(targetTables) == 0 {
		var err error
		targetTables, err = m.DiscoverTables(ctx)
		if err != nil {
			return err
		}
	}

	for _, table := range targetTables {
		if err := m.snapshotTable(ctx, table); err != nil {
			return err
		}
	}
	return nil
}

const snapshotBatchSize = 1000

func (m *MySQLSource) snapshotTable(ctx context.Context, table string) error {
	cols, err := m.DiscoverColumns(ctx, table)
	if err != nil {
		return fmt.Errorf("failed to discover columns for snapshot of %q: %w", table, err)
	}

	var colNames []string
	var pkCols []string
	for _, c := range cols {
		// The error is checked, not discarded. QuoteIdent returns "" when it
		// rejects a name, and appending that produced a malformed statement
		// that failed later with a syntax error naming nothing useful — and it
		// quietly weakened the assumption the query below is built on, which is
		// that every identifier in it has been through here.
		quoted, err := sqlutil.QuoteIdent("mysql", c.Name)
		if err != nil {
			return fmt.Errorf("column %q of table %q cannot be quoted safely: %w", c.Name, table, err)
		}
		colNames = append(colNames, quoted)
		if c.IsPK {
			pkCols = append(pkCols, quoted)
		}
	}

	if len(colNames) == 0 {
		return fmt.Errorf("no columns found for table %q", table)
	}
	colList := strings.Join(colNames, ", ")

	quotedTable, err := sqlutil.QuoteIdent("mysql", table)
	if err != nil {
		return fmt.Errorf("invalid table name %q: %w", table, err)
	}

	orderBy := "1"
	if len(pkCols) > 0 {
		orderBy = strings.Join(pkCols, ", ")
	} else {
		orderBy = colNames[0]
	}

	// Taken under the lock. The backfill runs on its own goroutine now, and
	// Close clears the handle from another one; reading the field directly was
	// a race that only became reachable when the snapshot stopped being
	// synchronous.
	m.mu.Lock()
	db := m.db
	m.mu.Unlock()
	if db == nil {
		return errors.New("the source was closed before the table could be read")
	}

	offset := 0
	for {
		query := fmt.Sprintf("SELECT %s FROM %s ORDER BY %s LIMIT %d OFFSET %d",
			colList, quotedTable, orderBy, snapshotBatchSize, offset)

		//nolint:gosec // G701: every identifier interpolated above went through
		// sqlutil.QuoteIdent, which validates the name and fails the call rather
		// than returning something unquoted — the table with its error checked
		// at the top of this function, the columns and the ORDER BY list in the
		// loop above. The remaining verbs are a const and an int. MySQL takes no
		// placeholder in any of these positions, so interpolation is the only
		// option and quoting is what makes it safe.
		rows, err := db.QueryContext(ctx, query)
		if err != nil {
			return fmt.Errorf("failed to query snapshot batch for %q at offset %d: %w", table, offset, err)
		}

		count, err := m.processSnapshotRows(ctx, rows, table, pkCols)
		rows.Close()
		if err != nil {
			return err
		}

		if count < snapshotBatchSize {
			break
		}
		offset += snapshotBatchSize
	}

	return nil
}

func (m *MySQLSource) processSnapshotRows(ctx context.Context, rows *sql.Rows, table string, pkCols []string) (int, error) {
	columns, err := rows.Columns()
	if err != nil {
		return 0, err
	}
	typeNames := sqlutil.ColumnTypeNames(rows)

	count := 0
	for rows.Next() {
		values := make([]any, len(columns))
		valuePtrs := make([]any, len(columns))
		for i := range values {
			valuePtrs[i] = &values[i]
		}

		if err := rows.Scan(valuePtrs...); err != nil {
			return count, err
		}

		record := sqlutil.RecordFromValues(columns, typeNames, values)

		if err := m.emitSnapshotRecord(ctx, table, record, pkCols); err != nil {
			return count, err
		}
		count++
	}
	return count, rows.Err()
}

func (m *MySQLSource) emitSnapshotRecord(ctx context.Context, table string, record map[string]any, pkCols []string) error {
	afterJSON, _ := json.Marshal(message.SanitizeMap(record))

	msg := message.AcquireMessage()
	if len(pkCols) > 0 {
		var pkVals []string
		for _, pk := range pkCols {
			cleanPK := strings.Trim(pk, "` ")
			pkVals = append(pkVals, fmt.Sprintf("%v", record[cleanPK]))
		}
		msg.SetID(fmt.Sprintf("snapshot-%s-%s", table, strings.Join(pkVals, "-")))
	} else {
		msg.SetID(fmt.Sprintf("snapshot-%s-%d-%s", table, time.Now().UnixNano(), uuid.New().String()))
	}

	msg.SetOperation(hermod.OpSnapshot)
	msg.SetTable(table)
	msg.SetAfter(afterJSON)
	msg.SetMetadata("source", "mysql")
	msg.SetMetadata("snapshot", "true")

	select {
	case m.msgChan <- msg:
		return nil
	case <-ctx.Done():
		message.ReleaseMessage(msg)
		return ctx.Err()
	}
}

func (m *MySQLSource) ExecuteSQL(ctx context.Context, query string) ([]map[string]any, error) {
	if err := m.init(ctx); err != nil {
		return nil, err
	}
	rows, err := m.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return sqlutil.ScanRows(rows)
}
