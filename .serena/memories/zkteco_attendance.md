# ZKTeco attendance clocks

Punches from ZKTeco clocks become attendance JSON for flows. User doc:
`docs/zkteco.md`. Two routes, one decoder:

- **Decoder** `pkg/comm/source/zkteco`: `Attendance.Body(loc)` names
  state/verify codes (`codes.go`, unknown -> "unknown", code always sent) and
  places the clock's wall time ("2006-01-02T15:04:05", no zone) in the
  device's IANA zone (empty = UTC). Message id `Attendance.ID()` =
  `serial:user:wallTime`, the dedupe key across live + log reads and ADMS
  resends. `FromAgent` reads the agent's record JSON.
- **Agent route**: device kind `zkteco` (proto `DEVICE_KIND_ZKTECO`,
  `ZktecoSettings`, `ZktecoStatus` on Device). Storage
  `internal/storage/agents_zkteco.go`: `AgentZKTeco` (TimeZone is server-only,
  not sent to the agent), `AgentZKTecoStatus` on `AgentPort.ZKTeco`.
  Comm key is a secret: `SealAgentDevices`/`OpenAgentDevices` (configsecrets
  "enc:") in the SQL and Mongo stores, `RedactAgentDevices` in every API view
  (`comm_key_set`), `KeepAgentSecrets` on PUT ("" keeps, "0" clears).
  `agenthub` `Delivery` carries `DeviceKind`/`TimeZone`; the Agent source
  decodes zkteco records whatever `format` is. Hub keeps the last 20 punches
  per clock in memory (`Hub.Recent`) for
  `GET /api/agents/{id}/devices/{device}/punches`.
- **ADMS route**: `zkteco.Receiver` (`Default`, mounted at `/iclock/` in
  `internal/api/server.go`; non-/api paths are already public in
  AuthMiddleware). Source `type: zkteco_adms` (serials, time_zone, names,
  allow_from). Clocks are keyed by serial in a `sourcebuf.PathRegistry`, so a
  probe (test connection) never takes a clock from a running flow. Unknown SN
  404, outside allow_from 403, buffer full 503, upload > 4 MiB 413. OPERLOG
  keeps only USER PIN+Name; FP/FACE/photos dropped. Handshake TransFlag asks
  for AttLog/OpLog/users only, sets nothing on the clock; getrequest is always
  "OK" (no commands). Ack is a no-op: the clock was answered when buffered.
  ADMS format is from the protocol docs, not yet checked on a real clock.
- **UI**: `ui/src/lib/agents.ts` (kind, `cleanDevice` drops comm_key_set and
  an empty key), `DeviceFormModal` `ZKTecoFields`, `pages/agents/ClockPage.tsx`
  (route `/agents/$agentId/devices/$deviceId`),
  `ZKTecoADMSSourceConfig.tsx`. Tests: `zkteco*.test.ts(x)`,
  `ui/__tests__/zkteco_e2e.spec.ts` (runs a real ADMS round trip).

Rules: never read or store templates, passwords, card numbers or photos;
never clear or change a clock.
