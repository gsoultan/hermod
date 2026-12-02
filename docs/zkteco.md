# ZKTeco attendance clocks

Hermod reads the attendance punches of ZKTeco clocks (and the many clocks sold under other
names on the same firmware) and hands each punch to a flow as JSON. There are two ways in,
and a clock uses one of them:

| | **hermod-agent** (port 4370) | **ADMS push** (`/iclock/`) |
| :--- | :--- | :--- |
| Who connects | The agent connects to the clock on the LAN | The clock connects to Hermod |
| Clocks | Every standalone clock with the 4370 protocol (TCP, or UDP on old black and white models) | Clocks with an ADMS / Cloud Server / PUSH menu |
| Delivery | At least once: a punch stays on the agent's disk until every flow reading it has finished | The clock is answered `OK` once its punches are in the flow's buffer |
| Set up in | Connections, Agents: claim the clock on the agent's page | Sources: a **ZKTeco clock (ADMS push)** source |

Choose the agent when the clock and Hermod are on different networks, when you need
at-least-once delivery, or when the clock has no ADMS menu. Choose ADMS when the clocks can
reach Hermod and you do not want to run an agent.

## What is read, and what never is

Only attendance punches: the user ID, the time, the state (check in, check out, break,
overtime), how the user verified, and the work code. With **Put names on punches** the user's
name is added.

Fingerprint, face, palm and finger-vein templates, passwords, card numbers and photos are never
read, stored or sent on. The agent never asks the clock for them. The ADMS receiver never asks
for them, and drops them if a clock sends them anyway. Hermod never clears the clock's log,
changes its users, or sets its time.

## The message a flow receives

```json
{
  "type": "attendance",
  "device_sn": "CN8R2134500127",
  "user_id": "1024",
  "name": "Siti Rahma",
  "uid": 7,
  "time": "2026-12-02T08:57:13+07:00",
  "state": "check_in",
  "state_code": 0,
  "verify": "face",
  "verify_code": 15,
  "work_code": 0
}
```

- `time` is the clock's wall time in the zone set for it (UTC when none is set), as RFC 3339.
  A clock stores its times with no zone, so set the zone.
- `state` is `check_in`, `check_out`, `break_out`, `break_in`, `overtime_in`, `overtime_out`, or
  `unknown`; `verify` is `password`, `fingerprint`, `card`, `face`, `palm`, or `unknown`. The code
  is always sent next to the name, so a code Hermod has no name for is not lost.
- `uid` is the clock's internal user number. It is 0 from ADMS, which does not send it.
- The message id is `<serial number>:<user ID>:<time>`. A punch read twice (live, and again from
  the log after a reconnect, or resent by a clock) has the same id, so a sink that keys on it
  writes it once.
- Through the agent the message also carries the Agent source's `agent_id`, `device_id`,
  `device`, `seq` and `received_at`.

## Through hermod-agent

On the agent's page a clock found by the scan is listed under **Found devices** as
`zkteco:<address>`; claim it. A clock on another subnet is added with **Add device**, kind
**ZKTeco attendance (port 4370)**. The scan runs only with `-scan-subnet` (see
[Finding LAN devices](hermod-agent.md#finding-lan-devices)) and probes TCP port 4370; a clock
already claimed is not probed again.

| Setting | Meaning |
| :--- | :--- |
| Address | `host` or `host:port`; the port is 4370 when left out |
| Protocol | TCP, or UDP for old black and white models |
| Comm key | The clock's Comm Key (Menu, Comm.). Stored encrypted, never shown again: the page says only that one is saved. Leave it empty to keep the saved one; `0` clears it |
| Device time zone | The zone the clock's times are in |
| Send punches as they happen | The clock tells the agent the moment someone punches |
| Put names on punches | Also reads the user list (PIN and name) every hour |
| Check the log every (s) | Reads the whole log to catch punches missed while offline. Default 60, at least 10 |
| Start from | New punches only (default), or every punch on the clock |

The agent remembers the newest punch it has written to its spool for each clock, so a restart
or a reconnect sends nothing twice. If the clock's log is cleared on the clock, the agent sees
the count shrink and starts again from the clock's oldest punch.

A claimed clock opens on its own page: its model, serial number, firmware, clock time, how full
its log is, and its latest punches beside the message a flow receives for the one selected.
Hermod keeps the last 20 punches of each clock in memory for this page; they are gone after a
restart. `GET /api/agents/{id}/devices/{device}/punches` answers the same list.

Read the clock in a flow with the **Agent** source, choosing the clock as the device. The
format setting does not apply: a clock's punches are always decoded.

## Through ADMS (push)

Add a **ZKTeco clock (ADMS push)** source (`type: zkteco_adms`) and use it in a running flow.
Then, on each clock, open Menu, Comm., Cloud Server Setting, and set Server address and Server
port to the Hermod address. The source form shows the host and port your browser reached Hermod
on.

| Config | Meaning |
| :--- | :--- |
| `serials` | The serial numbers of the clocks to accept, comma-separated (required). On the clock: Menu, System Info, Device Info |
| `time_zone` | The IANA zone of the clocks' wall time; UTC when empty |
| `names` | `true` puts names on punches, from the user records the clocks send |
| `allow_from` | CIDR ranges the clocks may send from, comma-separated; any address when empty |

The clock calls `/iclock/cdata`, `/iclock/getrequest` and `/iclock/devicecmd` on Hermod's HTTP
port. These paths are public, because a clock has no session: a clock is known by its serial
number, and one that no running source lists is refused (`404`) and keeps its punches. A clock
outside `allow_from` gets `403`. When the flow is behind, the clock gets `503` and sends again
later. An upload over 4 MiB is refused.

The serial number is not a secret. Use `allow_from`, or keep `/iclock/` reachable only from the
clocks' network, so nothing else can send punches in a clock's name.

The handshake asks a clock for attendance and user changes only, and sets nothing on the clock.
Hermod never sends a clock a command: `getrequest` is always answered `OK`.

### Limits

- The ADMS exchange is built and tested to the protocol as documented, not yet against a
  physical clock. If a clock does not send, check its Cloud Server menu and Hermod's log.
- The clock is answered once its punches are in the flow's buffer, before the sinks write
  them. If Hermod stops in between, those punches stay on the clock but are not sent again. Use
  the agent where that matters.
- The clock and the flow meet in one Hermod process, as for webhooks: point the clock at the
  Hermod that runs the flow.
