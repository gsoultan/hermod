# PostgreSQL CDC catch-up liveness (`pkg/comm/source/postgres`)

A walsender reading WAL it already has (pg_stat_replication state `catchup`) sends a keepalive
only when its client has been quiet for wal_sender_timeout/2, and WAL holding nothing for the
publication sends no data. Hermod replies every `standbyMessageTimeout` (10s), so without help a
catch-up is total silence. The engine's stream-silence watchdog (`pkg/engine/stall.go`,
3 x wal_sender_timeout/2, 90s by default) then rebuilt the workflow, and the new stream restarted
decoding from the slot's restart_lsn: a long enough catch-up never finished (production: 12 GB
kept, slot "catchup" for hours, restarts did nothing).

- Rule: the periodic standby update always sets `ReplyRequested` (`maybeSendStandby` →
  `sendStandbyUpdate(..., true)`). The walsender answers between WAL records, so a served stream
  is never silent. Exception: a transaction that spilled past logical_decoding_work_mem is
  replayed in one step at its commit, where replies are read only every wal_sender_timeout/2,
  still inside the 3x deadline.
- Second layer for that exception (and PG<15, which reads no replies during the replay at
  all): once a stream is silent for 2 standby intervals, `probeSilentWalsender` asks
  pg_stat_activity, over the metadata pool, for the walsender with the replication conn's
  backend PID. On the CPU (no wait event) or `IO` → `noteStreamActivity` and a rate-limited
  `CDC decoding` line. Waiting on the client, idle, a lock, no row, or a query error → nothing,
  so an unknown state never keeps a dead stream alive (`walsender_probe.go`).
- Replies to a server keepalive and the final confirm on stop do not request a reply.
- The 30s idle heartbeat measures distance to the WAL head (`walBehind`, replay LSN on a standby)
  and logs `CDC catching up ... behind <size>` at >= 16 MB, else `CDC connected, awaiting changes`.
- `standbyInterval` overrides the cadence for tests; the hub stream inherits it (`newHubStream`).
- Integration test: `TestACatchingUpStreamIsNotSilent` (60 x 100k-row transactions on an
  unpublished table; asserts longest silence <= 4 standby intervals).
- Operator workaround on an old build: `ALTER ROLE <hermod role> SET wal_sender_timeout = '30min'`
  (user-settable; reaches both the metadata and the replication connection; Hermod reads it from
  pg_settings, so the silence deadline becomes 45 min).
- caduceus already carries `ReplyRequested` on `replication.StandbyStatusUpdate` and `Keepalive`;
  when to ask is stream-owner policy, so it stays out of the driver. Hermod's replication stream
  runs on caduceus (`wire` + `replication`) since the pglogrepl removal; see
  [[caduceus_migration]].
- The source watches itself too (`consumeStream` → `checkSilence`): silent for 2/3 of
  `StreamSilenceThreshold` drops the connection and reconnects (`errStreamSilent`), so a
  partition is survived without the engine rebuild. Threshold is 0 until wal_sender_timeout
  was read, 3 min when it is 0 (keepalives off: only our replies keep the stream audible).
- One reconnect attempt is bounded (`streamReconnectTimeout`, 45s): the metadata pool runs over
  the same network, and a pooled connection frozen by a partition hung the reconnect forever
  (found by `TestDataLossNetworkPartition`). MySQL init has the same bound
  (`readerSetupTimeout`). Three failed reconnects in a row go to Read (`surfaceStreamFailure`).

