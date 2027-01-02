# Changelog

Notable changes to Hermod, newest first. Dates are ISO-8601.

This file starts at 1.0.0. Everything published before it was withdrawn — see
[The releases before this one are gone](#the-releases-before-this-one-are-gone).

## [Unreleased]

### Added — Browser Robot: work on a website that has no API

- **A new Browser Robot step** (AI group) opens a website in its own browser for each record, signs in, fills in
  forms and reads values or tables back into the record. Write the steps, or import a recording from Chrome's Recorder.
- **Or give it a goal** and let an AI model decide each action, within the websites you list.
- **It asks before it submits.** The record waits under Approvals with a picture of the page and the values
  filled in; **Rejected** is a way out of its own. Nothing is sent twice by a retry.
- **The Runs tab shows pictures** of what the robot saw at each step. Passwords are kept in the vhost's secrets and masked.
- The worker needs Chrome, or a headless Chrome container at `HERMOD_BROWSER_URL`. See
  [docs/browser-robots.md](docs/browser-robots.md).

### Fixed — DB Lookup's "no value for key path "" against table """

- **A DB Lookup that runs a SQL query or a Where Clause now says what went wrong when it finds nothing.** It used to
  blame an empty key path and an empty table, which such a step does not have. The error now says the query returned no
  row, and names each `{{ }}` value that was empty on the message.
- **A row whose column is NULL is no longer reported as "no row".** The error names the column, and says so when the
  lookup does not return that column at all.
- What happens to the message is unchanged: **When no row matches** still decides.

### Fixed — held messages were missing from the Approvals page

- **Approvals → Held messages showed nothing** until more than a page was waiting, because the list skipped its first
  page. The count beside it was right.
- **Secrets were empty after an approval.** A flow that went on after an approval did not know its virtual host, so
  `{{secret.NAME}}` in a later step found nothing.
- **Runs after an approval are in the run history**, and a run an AI agent or a robot holds shows as Waiting.
- **Run history worked only after a restart on a new install.** It is now kept from the moment setup ends.

### Fixed — the security gate sometimes lost its CI runner

- The vulnerability scan ran twice in the same job, and the second run had no memory or time
  limit. On some runs it took the runner down after 50 minutes and left no log. It now runs once.
  `scripts/security-check.sh` still scans by default; CI passes `--skip-vuln`.

### Added — what AI steps cost, and an answer cache

- **Every run and step shows its AI cost**, from the prices on the AI Budget page, next to its tokens.
  The agent's calls and Retrieve's embeddings are now in the run history too; they were missing.
- **The editor shows what a preview of an AI step will cost before you run it**, and what it did cost
  after.
- **An AI step can keep its answers** (Answer cache, off by default) and repeat one instead of paying
  for the same question twice. The kill switch and spent budgets still stop it.
- New metrics: `hermod_ai_cost_total` and `hermod_ai_cache_hits_total`.
- See [docs/ai-automation.md](docs/ai-automation.md#what-a-call-costs).

### Added — saved AI connections, data residency, Bedrock and Vertex

- **Save an AI provider once and choose it by name.** Connections has an AI connections tab: a
  provider with its address, model and key secret, a test button, and the flows that use it.
  Every AI step, the agent, fallbacks and Describe an automation can use one.
- **Limit where a virtual host sends data for AI.** An administrator allows any provider, only
  self-hosted servers, or self-hosted servers and named regions. A step that is not allowed is
  refused before anything is sent, and its flow does not start. Nothing is limited until you say so.
- **Amazon Bedrock and Google Vertex AI** are providers in every AI step, with a region you choose.
- **Upgrade the control plane before remote workers.** A new worker refuses AI calls while the
  control plane is older, because it cannot read the rule.
- See [docs/ai-automation.md](docs/ai-automation.md#saved-ai-connections).

### Changed — AI steps preview only when you press Run Preview

- An AI step used to run again a second after every edit, and each of those runs was a paid call.

### Added — Summarize and Translate steps, and five AI templates

- **Summarize** is a step of its own: choose a paragraph, bullet points or a headline, how long, what
  to focus on and the language. It writes to `summary`.
- **Translate** is a step of its own: name the fields and the language, and each translation is written
  beside the original, or in its place. All fields go in one call.
- Both used to be AI Prompt with a prompt filled in. Steps saved that way keep working.
- **An Approval step can show a summary to the person deciding** (**Summary to show**, `brief`), above
  the raw message on the Approvals page. An approval that has one opens for review instead of being
  approved from its row.
- **Five templates**: lead enrichment, a knowledge base kept in sync and one that answers questions from
  it, an approval copilot, and social listening. See [docs/ai-automation.md](docs/ai-automation.md#templates).

### Fixed — held messages missing from the Approvals page

- **Held messages are listed from the first one.** The list skipped its first 30, so the page said
  "Nothing is waiting for approval" while the badge beside it counted them.

### Fixed — Salesforce updates, upserts and batches

- **Updates and upserts no longer repeat the record's id in the request body.** It is in the address
  already, and Salesforce refuses a body that changes it.
- **A batch of records with different fields is written under the right columns.** The header came from
  the first record alone, and a value with a comma, quote or line break could shift the ones after it.

### Fixed — a dated model version was charged at the wrong price

- A provider that answers as `name-2026-11-01` is now priced as `name`. It was priced as `*`, or not at
  all, so a cost limit could be passed without notice.

### Fixed — a fresh install recorded no runs until it restarted

- After first-run setup, runs, traces and the per-workflow log stayed empty until the server was
  restarted. They are now recorded from the start.

### Added — what holds a replication slot back

- **Hermod names the transaction that keeps a PostgreSQL slot from moving on.** A transaction
  left open, in any database on the server, makes PostgreSQL keep all WAL since it began, however
  fast the flow reads. The Diagnosis tab, Home and the alerts used to call that a slow flow. They
  now say which session or prepared transaction it is, who opened it and for how long, with the
  command that ends it. Hermod never runs that command. Long reads that wrote nothing are not
  blamed, because they do not hold a slot.
- **Seeing since when needs `pg_read_all_stats`** for other roles' sessions. Without it the
  session is still named, and the check says which grant shows the rest.

### Added — a warning before a stopped flow loses its place

- **A stopped MySQL, MongoDB or Oracle LogMiner flow is flagged before its unread changes
  are deleted**, not only after. Home, the Connections badge, the source's Diagnosis tab and your
  notification channels say how long is left, once half of the time the database keeps its change
  log is used up, and again as an error at 80%. Oracle does not say when a backup job will delete
  archived redo, so there the warning gives no time.
- The Diagnosis tab now also works for MongoDB and Oracle LogMiner sources. MongoDB needs read
  access to `local`; without it the tab says so.

### Fixed — a running MongoDB flow on a quiet collection lost its place

- The place a MongoDB flow saves moved only when a change arrived. On a collection with no changes,
  the oplog moved on past it, and the next restart stopped with *Changes missing* although nothing
  was missing. The saved place now moves with the server while the flow runs, and never past a change
  that was not delivered yet.

### Fixed — MongoDB and Oracle flows say when changes are missing

- **A MongoDB flow stopped for longer than the oplog reaches back** failed every read with error 286
  and retried for ever, shown as a source that would not reconnect. **An Oracle LogMiner flow whose
  archived redo was deleted first** did the same, connected to a pluggable database with an
  unrelated-looking `ORA-65040`. Both now stop with *Changes missing*, as SQL Server, PostgreSQL and
  MySQL do: the flow page, Home and the alert channels say what is gone and since when, and an Editor
  chooses to re-read and continue or to continue with the gap.
- Continuing starts from the oldest change the database still has. On MongoDB that needs read access
  to `local.oplog.rs`; without it, and through `mongos`, it starts from now, and the message says so.

### Fixed — `hermod_postgres_slot_lag_bytes` was never set

- The metric was declared but always empty. It now shows, per workflow and slot, the WAL written
  since the position the flow last confirmed. The series goes away while the source cannot be
  reached and when the flow stops, so an old number never looks current.

### Added — a warning before Oracle's archive space runs out, and what polling sources miss

- **Hermod warns when the place Oracle archives redo to is filling up**, for sources that use
  LogMiner: at 85% and 97% full, on Home, in Connections, on the source's Diagnosis tab and in the
  notification channels, with the command to make it larger and when it fills at the last day's
  pace. A full area stops the whole database, and Hermod recognises that too, although Oracle then
  refuses its login. Grant `SELECT` on `V_$RECOVERY_FILE_DEST` and `V_$ARCHIVE_DEST` for it;
  without them the Diagnosis tab names what is missing. See [docs/oracle-cdc.md](docs/oracle-cdc.md).
- **Sources that poll say what they can miss** on their form and Diagnosis tab: MariaDB, YugabyteDB,
  DB2, Cassandra, ScyllaDB, SQLite, ClickHouse, and Oracle without LogMiner.

### Fixed — the ID field of a polling source was hidden while it was needed

- **The Incremental ID Field and Poll Interval now show while change capture is on.** On every
  polling source but Oracle the form showed them only when it was switched off, when nothing reads
  them, so a source made in the form had no ID field and read the same row over and over. Open such
  a source and set the field.
- **The setup notes of MariaDB, YugabyteDB, Cassandra, ScyllaDB and ClickHouse** asked for or named a
  binlog, a replication slot, a CDC log table or an engine that these sources never read.

### Added — Short Link: shorten an address in a workflow

- **A new Short Link step** (Advanced Transformations) makes a short link on your own
  [short](https://github.com/gsoultan/short) server for an address in each record and writes it to
  `short_url`, ready for an email, WhatsApp or push step after it. Set the ending, domain, expiry
  and password of the link if you want them.
- **A record gets one link**, however often it is retried, redelivered or replayed. Previews and
  dry runs check the server and key and make none.
- See [docs/connectors.md](docs/connectors.md) for what happens when short is busy, unreachable
  or refuses.

### Added — a MySQL flow goes on by itself after a failover

- **With `gtid_mode = ON`, a MySQL source follows a failover without stopping.** It remembers
  which transactions it has read by their GTIDs, and goes on from there on whichever replica took
  over. Before, every failover stopped the flow with *Changes missing* until someone chose how to
  continue. A flow that is already running starts keeping GTIDs once it has caught up; nothing
  needs to be set.
- **It still stops when going on would skip changes**: the new primary had already purged binary
  logs the flow had not read, the address now leads to an unrelated server, or the server was
  restored from a backup or reset.
- **Test Connection warns when `gtid_mode` is not `ON`**, with the commands that turn it on
  without a restart.
- See [docs/mysql-cdc.md](docs/mysql-cdc.md).

### Fixed — Stopping a MySQL change capture source could save a position inside a transaction

- **A source stopped in the middle of a transaction keeps the last safe position.** Closing the
  binlog reader could record the start of a transaction still being read as the place to resume
  from. It now resumes from the last position that was fully read and acknowledged.
- The same call also raced the reader while it was stopping, which failed the MySQL integration
  tests now and then.

### Fixed — Starting, running or previewing a workflow wrote into the caller's copy

- **Each start, manual run and preview now works on its own copy of the steps.** They used to
  write prepared settings into the copy they were given, which raced anything else reading it, such
  as a second worker sync.

### Fixed — DB Lookup failed with "connection reset by peer" behind PgBouncer

- **A lookup now reconnects by itself.** When PgBouncer or a firewall drops an idle connection
  without telling Hermod, the next lookup sent on it got `read: connection reset by peer` and its
  message failed. A lookup that only reads now runs once more on a connection that has just
  answered, after closing the other dead ones in the pool. One whose SQL can change data is not
  run twice.
- **When reconnecting fails too, the error says what happened and what to do**, on the Runs tab
  and the dead letters page: "The connection to the database was cut", with the steps to fix it.
- **Idle connections close after 30 seconds instead of 60, and any connection is replaced after
  30 minutes**, in the pool DB Lookup and Execute SQL use. A PostgreSQL source sets both with
  **Close idle connections after** and **Replace connections after**
  (`pool_max_conn_idle_time` and `pool_max_conn_lifetime` in a connection string), which also
  apply to the pool its sources and sinks share.

### Changed — a faster web UI that reports its own errors

- **Hovering a link loads the page before the click.** The page's code was never preloaded,
  although the router was set to; it is now, and Home, Flows, a flow and the editor also fetch
  their main data on hover.
- **The React Compiler is on**, so a change re-renders only the parts of a page it affects.
  `HERMOD_REACT_COMPILER=0` builds the UI without it.
- **A crash in one card, tab or drawer no longer blanks the page.** It shows "… could not be
  shown" with Try again, and the rest of the page keeps working.
- **Browser errors reach the server**: `POST /api/ui-errors` logs them and counts
  `hermod_ui_errors_total`. Unit and browser tests now fail on any error the page logs.
- **The login page loads faster.** It now loads only its share of the component stylesheet
  (113 kB instead of 305 kB); the rest loads in the background while you sign in. Nothing
  looks different.
- **Home updates as soon as something changes.** Its flow, error, dead-letter and event lists
  refresh when the live status connection reports a change, and poll every 5 minutes instead
  of every 30–60 seconds while that connection is up.
- Fixed along the way: the email layout builder lost focus on every keystroke and its blocks
  could not be selected; the setup wizard switched "Use raw connection string" back to the
  builder on the first keystroke; the login page's background icons moved on every keystroke.

### Changed — completed form submissions are deleted after 30 days

- **Form submissions used to be kept forever.** Every answer a form receives, uploaded files
  included, is saved in the platform database's `form_submissions`, and nothing ever deleted a
  row once its workflow had finished with it. The hourly retention sweep now deletes completed
  submissions older than *Settings › Platform › Form Submission Retention (Days)*, default 30;
  `0` keeps them forever. Pending and processing submissions are never deleted.
- **On upgrade, the first sweeps delete every completed submission older than 30 days.** Set the
  retention to `0` (or longer) before upgrading to keep them. The sweep deletes in batches of 100,
  at most 50,000 an hour, so a large backlog is cleared over several hours. PostgreSQL reuses the
  freed space but does not shrink its files; giving the disk back is `VACUUM FULL` or `pg_repack`.
- New index `idx_form_submissions_status_ts` on SQL stores, and `(status, timestamp)` on MongoDB.
### Added — Read File: use what a form's uploaded file holds

- **A new Read File step** (Structure & Parsing) reads a file a record carries — a form's upload
  field, one upload object, base64, a `data:` URL, text or bytes — and decodes the base64 itself.
  It reads Excel (.xlsx), OpenDocument sheets (.ods), CSV, TSV, JSON, JSON lines, XML, plain text
  and the text of Word files (.docx). The format is detected from the contents first, then the name
  and type, so a renamed workbook is still read as one. Spreadsheets give one object per row, keyed
  by the header row, with numbers, booleans and dates (ISO 8601) kept; Explode after it sends one
  record per row, and the editor adds that Explode with one button.
- **Bounded and streaming.** A file is at most 10 MB by default (64 MB at most) and 10,000 rows
  (100,000 at most); a zip-based file may inflate to ten times the size limit and never past
  256 MB, checked before anything inflates; cells, cell text and Word text are capped. Excel is
  read by a streaming scanner rather than an object model: 10,000 rows take 26 ms and 5.5 MB where
  the library took 410 ms and 105 MB. The base64 is dropped from the record once read. PDF and the
  old binary .xls/.doc are refused with a reason. Fuzzed for panics across every format.

### Added — hermod-agent runs behind Cloudflare Tunnel, proxies and slow links

- **hermod-agent can connect over `wss://`.** Cloudflare Tunnel public hostnames do not carry
  gRPC, so Hermod now also serves the agent stream over a WebSocket at `/api/agent-tunnel` on its
  HTTP port, and `-server wss://hermod.example.com` uses it. Cloudflare Access service tokens are
  sent with `-cf-access-client-id` and `-cf-access-secret-file`. Both transports go through an
  `HTTPS_PROXY`, and `-service install` carries the proxy settings into the service.
- **Slow and unreliable links.** Optional gzip (`-compress`), keepalives the server accepts,
  jittered reconnects, and a handshake that gives up after 60 seconds instead of hanging.

### Changed — hermod-agent uses far less CPU, memory and disk I/O

- The spool, framing, device reader and uplink no longer allocate per record: sending a batch
  went from 1,556 allocations to none, reading a connection from 114 to none, and spool stats
  from a 1.3 ms rescan to 275 ns. Acknowledgements are written to disk at most once a second.
  An idle agent no longer wakes up at all.

### Fixed — hermod-agent stability

- A corrupt spool frame no longer stops delivery: the rest of its segment is counted as dropped.
- A TCP listener device survives transient accept errors and caps its connections; a command
  written to a device that never accepts it no longer blocks that device forever.

### Fixed — average latency counted time spent paused on a failure

- **Average latency included the time a message sat paused waiting for someone to retry or skip
  it.** A flow set to pause on a failure that was held for 47 minutes read about 4.7 minutes of
  average latency afterwards, and kept reading it while the flow was quiet, because the average
  only moves when messages arrive. The paused time is now left out of each message's latency, of
  the processing-time metric and of the latency-spike check.
- **Large latencies read in a unit that fits.** Home's Average latency tile, the Tuning tab, the
  proposal before/after table, the model call log and the steps of a message trace go from ms to
  seconds, minutes and hours as the figure grows, instead of "282,188 ms". The tile's note now
  says "per message", which is what the figure is.
### Added — a running step says it is running

- **Each step on a streaming flow's canvas now says Active or Idle.** A running webhook, CDC or
  queue flow used to draw only its lines: the line into a step moved while records crossed it,
  and the step itself stayed plain whether it was working or not, coloured only when something
  was wrong. A step now carries a pill in its header, on the flow's page and in the editor:
  **Active** with a green edge while a record has crossed a line into or out of it in the last
  three seconds (the window the lines move in) or a run is in flight there, and **Idle**
  otherwise, with how long once that is a minute or more. A step with a problem says what it is
  (Failing, Behind, Stopped, Stuck, Held) and keeps its orange or red ring. Nothing is shown
  while the flow is stopped or its live data is paused, and a scheduled flow keeps drawing each
  run step by step.

### Changed — Redis runs on caduceus

- **Every Redis connection now goes through caduceus's Redis client instead of go-redis**, which
  is no longer a dependency: the Redis Stream source and sink, the Redis Set sink and
  transformation, Redis Lookup and the Redis state store. Settings, addresses (`host`,
  `host:port`, `redis://`, `rediss://`), TLS, ACL users, databases and what each node writes are
  unchanged; caduceus speaks RESP3 and falls back to RESP2 for Redis before 6.
- **A refusal on connect is reported as Redis wrote it.** Redis in protected-mode or at
  maxclients writes its reason and hangs up; go-redis took that line for HELLO's answer and
  reported the EOF that followed, so Hermod wrapped every connection to recover it. caduceus
  returns the refusal itself, and the wrapper is gone. The "what to check" guidance now tells
  refusals apart by the reply's kind (`NOAUTH`, `WRONGPASS`, `DENIED`, `NOPERM`) rather than its
  wording.
- The state store and the stream source still give up on a server that stops answering after
  three seconds (plus the one-second wait of a stream read) when the caller set no deadline, as
  go-redis's read timeout did.

### Fixed — approving a release behind Cloudflare Tunnel

- **Approving a release showed "Not done: EOF" when Hermod sits behind Cloudflare Tunnel.** The
  approve request has no body, and cloudflared forwards an empty body without its length, which
  Hermod read as a body to decode; it answered 400 with the decoder's bare "EOF". Approve, reject
  and rollback, here or from the sending server, and vhost rename decisions now take an empty body
  whatever its length says. A source snapshot behind the tunnel no longer drops the tables asked
  for. An endpoint that needs a body and gets none now says so instead of "EOF".
### Changed — a flow whose vhost promotes nowhere is no longer a dead end

- **Promote said "Nothing is connected for Osiris … An administrator connects it under Settings ›
  Environments › Setup" and stopped there.** A route belongs to a vhost, not to a flow, so a flow
  moved to a new vhost has none until that vhost is connected. The dialog now says "Osiris doesn't
  promote anywhere yet" and offers the way out: an administrator gets **Connect Osiris to
  Production**, which opens **Add vhosts** with Osiris ticked; anyone else gets **Ask an
  administrator**, a request shown with **Connect** and **Dismiss** on the Approvals page and
  counted in its badge. It also lists the secrets the flow reads, so the values production will
  need are no surprise once the vhost is connected.
- **Moving a flow to another vhost said nothing about promotion.** Flow settings now shows a
  **Promotion** row before the save: where the new vhost promotes, or that it promotes nowhere
  (with **Connect** for an administrator), and, when the flow is already live on production in
  the old vhost, that production will refuse a send from the new one until that copy moves too.

### Fixed — MySQL and MariaDB as the platform database

- **Hermod would not start with MySQL or MariaDB as its own database.** The first table it
  created was refused ("BLOB/TEXT column 'id' used in key specification without a key length",
  error 1170), so setup and every start failed. The shared schema is now rewritten for those
  engines as each statement runs: key and defaulted text columns are `VARCHAR(255)`, the rest
  `LONGTEXT`/`LONGBLOB` (TEXT and BLOB stop at 64 KiB there), times are `DATETIME(6)`, tables use
  a binary collation so names and ids compare as they do on SQLite and PostgreSQL, and the
  reserved names `key`, `schema` and `schemas` are quoted. Indexes, which MySQL's lack of
  `CREATE INDEX IF NOT EXISTS` had silently skipped, are created. The connection gets
  `parseTime=true`, without which no time could be read back, and, unless the connection string
  names one, a strict `sql_mode` that accepts an unset time, which MySQL 8's default refused.
  Checked on MySQL 8.0 and 8.4 and MariaDB 10.5 and 11.

### Fixed — workflows stopped or slowed by connectors and transformations

- **MySQL and MariaDB connections with a password holding `@ ! # $ & + / : ; = ?`, a space or
  `%` were refused.** The connection string escaped the user and password, which the MySQL driver
  never unescapes, so the server saw a different password. It is now built by the driver's own
  formatter, which writes them as typed.
- **A Lua script or WASM module that never finished held its workflow forever.** It ignored the
  context, so stopping the workflow did not end it and nothing failed. A run now stops when the
  workflow stops, or after 30 seconds for one record, and fails that record with an error saying
  the script did not finish.
- **A WASM module built with a name section (Rust and TinyGo builds) ran for one record at a
  time;** every record that overlapped failed with "has already been instantiated". Each record
  now runs its own anonymous instance.
- **The Sampling node could panic under load.** One random generator, not safe for concurrent
  use, was shared by every workflow.
- **The Stat Validator's baseline was shared by every workflow** checking a field of the same
  name, so one workflow's values made another's anomalies, and with action "drop" failed them.
  The baseline is now the node's own.
- **Discord, Slack, LinkedIn, Instagram, Facebook, X and TikTok sources deepened their stack by a
  frame on every empty poll**, given back only when something arrived, and Discord, Facebook,
  Instagram, LinkedIn and Slack panicked on a reply missing an `id`, `ts` or author field.
### Fixed — a panic in one connector no longer stops every flow

Several connectors read on goroutines of their own: the PostgreSQL CDC stream, query poller and
shared-slot reader, the MySQL binlog reader, the MongoDB initial load, the RabbitMQ consumer, the
WebSocket reader and its replies, gRPC replies, MQTT publishes, the transaction-group reaper and
the Cassandra connect. A panic on any of them ended the Hermod process, and every flow on it with
the one that met the bad record. Each now turns the panic into an error for its own flow, which
fails with "panic in …" on its log and the stack in the process log, and is started again from
where its source last confirmed. A panic in the loop that hands the buffer to the sinks used to be
logged and dropped, leaving the flow "running" with nothing draining it until the stall watchdog
restarted it a minute later; it now fails the flow at once.

### Fixed — a flow restarted over and over now says so

The worker restarts a flow when its saved config differs from the running one, and logged one
INFO line per restart without saying what differed. A flow restarted six times in ten minutes now
gets an ERROR on its own log naming what the worker saw change, and the restart line names it too.
### Fixed — every flow restarted every 10 seconds

Starting a flow wrote a sink's Sequential setting, and prepared transformation settings, into the
copy of the flow the worker compares against storage. That copy never matched storage again, so
each sync logged `Worker: config changed, restarting` for every running flow and restarted it,
every 10 seconds, though nobody had changed anything. Most flows lost little, but a CDC flow behind
on its replication slot went back to the slot's restart point on each restart and never caught up
while its WAL kept growing. The worker now keeps its own copy of the flow as saved.

### Added — Windows install steps for a new agent

Add agent and New token showed only the Linux and macOS commands, though hermod-agent runs as a
Windows service. The token is now shown with a Linux or macOS / Windows switch; Windows gives the
Administrator PowerShell steps that put the token in a file only SYSTEM and Administrators can read
and install and start the service.

### Fixed — workflow names are saved without surrounding spaces

A name typed or pasted with a space at either end, such as `Class To Catalog Syncronization `,
looked the same everywhere but a search or a query by its exact name did not find it. Names are now
trimmed whenever a workflow is saved, by the editor, an import or any other path. A name of only
spaces is refused. Names already stored with spaces are trimmed once when Hermod starts.

### Added — ZKTeco attendance clocks

Hermod reads the punches of ZKTeco attendance clocks and hands each to a flow as JSON: the user
ID, the time in the clock's zone, the state (check in, check out, break, overtime) and how the
user verified, with the codes named, and optionally the user's name. Two ways in:
**hermod-agent** reads a clock over port 4370 (TCP or UDP), live and by checking its log, sends
each punch once, finds clocks with the subnet scan, and keeps the Comm key encrypted and
write-only; and a **ZKTeco clock (ADMS push)** source receives clocks that push to `/iclock/`,
accepting only the serial numbers it lists. A claimed clock has its own page with its status and
latest punches. Fingerprint, face and other templates, passwords, card numbers and photos are
never read, and Hermod never changes a clock. See [ZKTeco attendance clocks](docs/zkteco.md).

### Added — hermod-agent in the app

hermod-agent had a REST API and nothing in the UI. **Connections → Agents** now lists each agent of
the vhost with whether it is connected, the machine it runs on and its devices; **Add agent** shows
the token once with the commands that install it. An agent's page shows its host, version and spool,
the devices it found (serial and USB ports, HID scanners, LAN devices from mDNS or the Modbus scan)
and the devices claimed on it. Every kind is claimed or added there: serial (an ESP32 on USB), TCP,
UDP, Modbus TCP and RTU, and USB HID, with framing and saved commands; a command can be run and its
reply read, and the token replaced. The Agent source and the Agent device sink can be picked in the
Sources and Sinks forms and in the workflow editor.

### Added — a scheduled flow shows its run as it happens

A cron flow's live view looked idle while it ran: its steps take milliseconds, the status frame
arrives every one to five seconds, and every card read "1 processed" and every line "0/s". The engine
now records the progress of one run at a time (at most one a second) and sends it on the existing
status frame, so it also comes through remote workers. On a flow with a cron source, the view draws
that run: a strip says the run is in progress, how long it has taken against the usual time and how
many steps are done, working, failed, skipped or waiting; the working step is highlighted with its
timer and followed on the canvas; each step shows how long it took or why it failed; the lines a
record crossed are marked, with a moving dot on the line into the working step; and branches not
taken are dimmed. Between runs the strip counts down to the next run and sums up the last one,
names the step a failed run stopped at, and can replay the last run. A desktop lists the run's steps
on one time axis beside the canvas; a phone has them in a sheet. Next runs come from a new
`GET /api/workflows/{id}/schedule`. Streaming flows and the editor are unchanged.
### Fixed — flows recorded every message step by step, and nothing let you turn it down

Hermod's own database kept growing because every flow saved from the editor recorded **every**
message for the Runs tab: each step, with its payload, kept 7 days. The editor set the rate to 100%
by itself and showed no control for it, and a flow set to record nothing (through the API or the
advisor's suggested fix) went back to 100% the next time anything in it was saved, because the
server leaves a rate of 0 out of the workflow and the editor read the missing field as 100%. The
flow's Trace Retention and Audit Log Retention dropdowns were drawn but connected to nothing, so
choosing "1 Day" changed nothing. And **Settings › Platform › Log Retention (Days)** was saved but
never read: logs were always kept 30 days.

- A new flow records 1 message in 100. The flow's settings now show **Record runs step by step**
  (Off, 1, 5, 10 or 25 in 100, or every message), and a missing rate loads as Off.
- Trace Retention and Audit Log Retention are saved with the flow.
- The hourly sweep keeps logs for the chosen Log Retention (Days); 0 keeps them forever, and a flow's
  own window still wins. Nothing saved, or a value that is not a whole number of days, keeps 30.

Deleted rows free space inside PostgreSQL's tables for new rows, but the files do not shrink. To give
the space back to the disk after the sweep has caught up, run `VACUUM (FULL, ANALYZE)` on the largest
tables in a maintenance window (it locks the table), or use `pg_repack` to do it online.

### Added — every error in every flow, in one place

Seeing why flows failed meant opening each flow and reading its log, runs and dead letters one by one;
a failure was summed nowhere. **Activity › Errors**, now the first tab of Activity, lists every
problem across every flow: messages failing at one step or sink for one cause, grouped and counted,
and flows that stopped on an error. Each row reads where it stands ("Still failing", "Stopped", "No
failures since 14:33"), how many messages failed and since when, and opens in place to show the
error or Hermod's diagnosis with its best fix, and links to the flow, a failed run and the flow's dead
letters. Editors can mark a problem fixed; it comes back if it fails again. Home replaces its row per
stopped flow with one row ("2 flows are failing, 1 has stopped") and the top three problems, and the
Activity sidebar item shows how many need fixing. A new alert goes through the configured channels
when messages keep failing in a running flow, at most once every 15 minutes per problem, and another
when it has been quiet for 15 minutes. Both are on by default and can be switched off under Settings ›
Connectivity › Failure alerts. A flow that stops still gets only the existing Workflow Error alert.
Problems are kept for 30 days in a new `workflow_errors` table (SQL) or collection (MongoDB).

### Changed — a timed-out lookup says what to do, laid out, instead of one long sentence

When a DB Lookup ran out of time, Hermod already checked why, but showed what it found as one
sentence: the verdict, the ping, Hermod's connections, every index it proposed with its SQL, and the
driver's cause, joined with colons. A query with five wrapped columns made it 2,600 characters on the
**Runs** tab and the dead letters page. Those pages now lay it out: what happened in a line, the
evidence as short facts ("Database answered in 3ms", "6 of 20 connections busy", "5 full table
scans"), and what to do as numbered steps, best fix first, with each proposed index's SQL on its own
to copy, a button to copy them all, and a link to the step in the editor. The figures and the full
error are still there, behind **Technical details**. The dead letters list shows the headline and how
many fixes were suggested. The error's text is unchanged, so logs read as before.

### Fixed — the SQL builder could not open a connection whose details are its vhost's secrets

Running a query in the SQL builder of an Execute SQL, DB Lookup or Batch SQL step failed with
`unresolved reference(s): secret "NAME"` when the connection's host, port, user, password or
database is a `{{secret.NAME}}` saved in its vhost, while Test Connection on the same connection
passed. The builder sent the connection without its vhost, and the server's own paths for a
statement that may write and a query bound to the message's values dropped the vhost as well, so
the references were looked up as global secrets only. The builder now sends the connection's vhost
with the query, the schema calls and the speed check, and the server resolves the secrets in that
vhost on every path; the caller's access to the vhost is checked first, as it already was. Pools
opened this way are kept apart per vhost, since the same config text names a different database
in a different vhost.

### Fixed — an Execute SQL step in a simulation blamed a statement that never failed

A simulation whose run went past the preview's 30-second limit failed its next Execute SQL, DB Lookup
or SCD step with "preview: recover from the previous statement's error: sql: transaction has already
been committed or rolled back". No statement had failed. The preview's database transaction is bound
to the request, so when the limit passed it was rolled back while the steps went on running, and on
PostgreSQL the savepoint kept around each statement could no longer be released. The step now says
what happened: it did not run because the preview's database work was already rolled back, and why,
for example "the preview ran past its 30s time limit". The same holds on every database, where the
step used to show only database/sql's bare message.

### Changed — an API that says "slow down" makes a step slower, never failed

An API Lookup, an AI step and an AI Retrieve step treated a 429 Too Many Requests or a 503 Service
Unavailable as a failure. The lookup also spent its own retries on it at a fixed delay, ignoring the
`Retry-After` the API sent, and then failed the message, or wrote its default value into it as if the
API had answered. These answers now count as busy, the way they already did for the HTTP sink: the
step stops at once, and the engine waits as long as the API asked before trying the message again.
An API Lookup's default value and error policy no longer apply to a busy answer.

AI steps on a model provider (OpenAI, Anthropic and the other `pkg/llm` adapters) do the same once
their own few retries give up on a 429, 503 or Anthropic's 529 overloaded. One 429 stays a failure:
OpenAI's `insufficient_quota`, sent when an account is out of credit. Waiting would not end it, so it
is neither retried nor waited out, and the message fails naming it.

A step that waits for room is logged once as information while it has messages waiting, not as a
warning for every message that waits. An API refusing one request in fifty used to fill the log with
warnings for a workflow that lost nothing, and under heavy traffic those log writes grew with the very
load that made the step wait.

### Fixed — a lookup that waited its turn showed as a failed run, and could still fail

On v1.27.1, behind a small PgBouncer pool (`default_pool_size = 5` with a reserve pool) and with
the source's **Max connections** left blank, a DB Lookup next to long Execute SQL steps showed
"no answer from the database within 30s ... an unnamed workflow (SQL step, running 30s)" on the
Runs tab.

- Each busy attempt was saved as a failed step, even when the engine waited and the lookup then
  succeeded. Only the step's final result is saved now. The run shows how long the step waited
  for a free connection and which workflows' steps held the database, by name.
- A lookup could still fail. It decided whether to wait by asking if the database was queueing,
  and Hermod only noticed the queue once its own test query came back, which could be after the
  lookup had given up. The queue is now noticed while that test query is still waiting.
- Hermod could raise the share of connections it had learned while the database was still
  queueing. A further queue now only lowers it.
- With Max connections blank, Execute SQL steps and source polls had no ceiling at all. They now
  keep a quarter of the pool's 20 connections free for lookups.
- SQL steps were not tagged with their workflow, so they showed as "an unnamed workflow". They
  now name their workflow and step.
- The error asked you to copy PgBouncer's `pool_size` into the source. It now says what Hermod
  is doing about the wait instead.
- A lookup that ran out of time with nothing of Hermod's in the way said only "raise the step's
  time limit". Hermod now checks straight away and the error says which it was: the query is
  slow, with what its plan reads and the index or rewrite that fixes it; it waited on a lock,
  with the table and the session holding it; or the database did not answer a ping either.

### Added — the Tuning tab says what Hermod fixed on each database, and what needs you

A new **Databases** section on the Tuning tab lists each PostgreSQL database a flow reaches.
Under **Fixed by Hermod** it shows how many connections Hermod found it really gets there and how
many it keeps free for lookups, and when it held long queries back so lookups kept moving. Under
**Needs you** it lists only what Hermod cannot change: a long query in one of the flow's steps,
other flows' long queries on the same database, and a PgBouncer pool smaller than Hermod is set
to use.

### Added — a source database's Diagnosis tab, and a speed check in the SQL builder

A PostgreSQL source's page has a **Diagnosis** tab: how Hermod reaches the database (directly or
through PgBouncer, found by itself), Hermod's own queries on it now and what they wait on, who
holds locks, long queries, idle transactions, how close the connection limits are, and PgBouncer's
pool figures when its user may read them. It only reads, and never shows query text beyond its
first keywords.

The SQL builder has a **Speed** tab. It plans the statement without running it and reads the plan
against the tables' indexes. For `date_trunc('day', col) = value`, which reads the whole table
although `col` has an index, it offers the whole statement rewritten as a range on the column,
which selects the same rows through that index, with **Apply to the query** and the planner's
estimate of how much less work it is. The rewrite is planned before it is offered. The Tuning
tab's lookup check shows the same rewrite.

### Fixed — lookups no longer time out when Hermod's own long queries fill PgBouncer

Reported with PgBouncer giving the hermod user 12 server connections: long reporting queries run by
Hermod held all 12, and every DB Lookup behind them failed after 30s with "the wait was in the
database or PgBouncer". Hermod now handles this by itself:

- **It learns its real share of connections.** Each Postgres source gets a canary, `SELECT 1` on a
  connection of its own every 5 seconds. When the canary has to queue, PgBouncer has nothing free, and
  the number of queries Hermod has running at that moment is its share. It then gives room back one
  connection every 10 minutes while the canary stays quick. Nobody has to copy PgBouncer's pool_size
  into the source.
- **It keeps a quarter of that share free for lookups.** Source polls and Execute SQL steps wait for
  one of the other three quarters (9 of 12). Max connections on the source still caps it, and
  `pool_lookup_reserve` in the connection string sets the reserve explicitly. Queries already running
  keep their connections until they finish; Hermod does not cancel them.
- **A step that waits for a connection waits instead of failing.** A lookup that times out while the
  database had no connection free, or behind Hermod's own long queries, is busy, and the engine waits
  for room and asks again; the message is not dead-lettered. The same goes for an Execute SQL step that
  timed out waiting for its slot, since it never reached the database.
- **The error names who holds the database**, for example `workflow "nightly-report" (source poll,
  running 1h57m)`.
### Fixed — Hermod's PostgreSQL sessions are named in pg_stat_activity

Hermod's PostgreSQL connections reported no `application_name`, so a DBA looking at a busy
database could not tell Hermod's sessions from anyone else's. Sources and sinks now connect as
`hermod`, and DB Lookup, Execute SQL and the other per-message SQL steps as `hermod-sql-steps`.
The name also shows through PgBouncer. An `application_name` in the connection string, or
`PGAPPNAME`, still wins.

### Changed — an idle workflow costs 11 goroutines instead of 139

Each running workflow used to start 128 message workers as it started, whether or not a message
ever arrived. They now start as messages arrive: a message with an ordering key still always goes to
the one worker that owns its key, so per-row order is unchanged, and a message without one starts
another worker only when none is free. Measured on 10,000 idle workflows: 139 → 11 goroutines and
172 → 49 KiB each; 1,000 busy workflows hold 16k goroutines instead of 140k.

### Fixed — a workflow saved while the retention sweep ran lost its first traces

The hourly sweep that reclaims the traces of deleted workflows reads the workflow list first and the
traces later. A workflow created in between was missing from the list, so the traces it had already
written were deleted as a deleted workflow's: a manual run made right after saving could show only
its last step. The sweep now records when it read the list and only reclaims traces older than that,
on SQL, MongoDB and Pebble; a workflow that really was deleted loses the rest on the next sweep.

### Changed — scheduled workflows run one at a time and know their last successful run

A cron source used to fire on every tick, whether or not the last run had finished. When a run took
longer than the interval, the next one overlapped it. The two fought over the same rows and
connections, each ran slower than the last, and every run ended in a timeout. Now:

- **One run at a time.** A tick that comes while the last run is still going is skipped, and the next
  run carries `skipped_ticks`. If the engine never reports back on a run, the schedule stops waiting
  after **Longest a run may take** (`max_run_duration`, default `1h`) and treats it as failed.
- **The last successful run.** Each run carries `{{meta.last_success_at}}`: when the last run that
  succeeded was due (RFC 3339, UTC; empty before the first). It moves only when a run succeeds, and it
  is saved with the source's state, so it survives a restart. A query that reads "changed since then"
  instead of a fixed window such as `now() - interval '1 day'` does less work on every run, and loses
  nothing when runs fail for a while:
  `"LastUpdated" >= COALESCE(NULLIF({{meta.last_success_at}}, '')::timestamptz, now() - interval '1 day')`.
  Each run also carries `{{meta.scheduled_at}}`.

Sources hear how each run ended through the new optional `hermod.RunFinisher` interface. It isn't
`Ack`: `Ack` is skipped for a failure that wasn't parked, and is sent for one that was.
### Changed — a busy database makes a lookup or SQL step slower, never failed

A `db_lookup` or `execute_sql` step whose database has no room now waits for room instead of failing
the message, the same way a busy sink does. Two answers count as "no room":

- The server refused the step with SQLSTATE `53300` (too many connections) or `57P03` (cannot
  connect now). It sends both before running anything, so repeating a write is safe.
- For `db_lookup` only, the step ran out of time while every one of Hermod's connections to the
  source was in use. It queued inside Hermod and never reached the database. A lookup that had a
  connection and was still too slow is an ordinary failure, as before.

The engine waits the step out with the same backoff as a sink, and the stall watchdog doesn't count
the wait as stuck, so the workflow isn't restarted. A preview or test run has nothing to wait on
its behalf and reports the busy answer. Other steps can join in by returning `hermod.ErrBusy`. The
engine offers itself to the steps it runs as a `hermod.BusyWaiter` in the context.

### Changed — a busy destination makes a flow slower, never failed

A sink that answers "busy" now waits for room instead of failing. "Busy" here means a PostgreSQL
server out of connection slots (SQLSTATE `53300`, `57P03`), or an HTTP endpoint answering
`429 Too Many Requests` or `503 Service Unavailable`. Before this, a busy answer was an ordinary
error, which caused three problems:

- It used up the sink's retries (3, 100 ms apart, by default) in a fraction of a second, so the
  message went to the dead letter.
- It counted towards the circuit breaker, which showed the sink as `error:circuit_breaker_open`.
- Since nothing completed, the stall watchdog had the workflow restarted, adding a reconnect to a
  destination with no room.

Now the write backs off, from the sink's retry interval up to 30 s. It honours `Retry-After` up to
5 minutes and tries again until it goes through. It doesn't spend retries, isn't counted by the
breaker, and isn't treated as a stall. The sink shows `waiting` until it has room. A destination that
doesn't answer at all is still a stall, and every other error is retried and counted as before.

Sinks report it by wrapping the new `hermod.ErrBusy`, or with `hermod.Busy` when the destination
said how long to wait.
### Added — a load test for many workflows on shared databases

`internal/test/scale` measures what each running workflow costs while idle, and what happens to
delivery when thousands of workflows share the same source and sink databases: success rate,
delay percentiles, peak connections, goroutines and heap. It runs against a real PostgreSQL (or
PgBouncer) when `HERMOD_SCALE_DSN` is set, and CI runs a small version of both. The first numbers
are in BENCHMARKS.md: an idle workflow costs 139 goroutines, and on one worker the delay grows
from 0.5 s at 1,000 workflows to 13 s at 3,000 while the database is far from its limit.

### Added — Telegram setup that finds the chat for you

The Telegram sink and the Telegram alerts under **Settings → Connectivity** now set up in three
steps instead of two bare fields. **Create a bot** links to @BotFather and checks the token
(**Check bot** names the bot). **Choose who gets the messages** has a Person / Group / Channel
switch, says what to do in Telegram for each, with one-tap links that open the bot to press Start
or add it to a group or, as an administrator that can post, to a channel, and **Find my chats**
lists the people, groups and channels the bot has seen so you pick one instead of hunting for a
chat ID. A group with topics lists its topics, and the sink and alerts can now post into one
(`message_thread_id`; empty posts in General). **Check it works** sends a real test message and
names the chat it reached.

Refusals say how to fix them, in the editor and in a failed run: a person who never pressed Start,
a bot not in the group or not an admin of the channel, a removed topic, a rejected token. A group
upgraded to a supergroup gets a button that switches to its new ID. The chat list reads the bot's
pending updates without confirming them, so nothing else reading the bot loses messages; a bot
whose updates go to a webhook (a Telegram chat source) says so and leaves the ID to be typed.

### Fixed — DB Lookup no longer times out queued behind its own connection pool

DB Lookup, Execute SQL and the other per-message SQL steps do not use the source's shared pool
from the fix below; they have a pool of their own per source and worker, and three things in it
made lookups give up with "no answer from the database within 30s" under many workflows:

- It was capped at 20 connections whatever the source said. It now takes its size from the
  source's **Max connections** (`pool_max_conns`), and still defaults to 20.
- Setting **Max connections** broke it outright: `pool_max_conns` was sent to the server as a
  startup parameter, and PostgreSQL and PgBouncer both refuse the connection for it.
- It pinged the database before every lookup, so each lookup took a connection twice and made
  two round trips. A pool that answered in the last 30 seconds is no longer pinged again.

It also gets the PgBouncer detection the shared pool got: through a PgBouncer the connection
string does not name, it no longer uses server-side prepared statements, which transaction
pooling breaks ("prepared statement ... already exists"). A lookup that runs out of time now
says where it waited: queued in Hermod with every connection busy, or in the database or
PgBouncer.

### Fixed — many workflows on one PostgreSQL source no longer time out waiting for a connection

All workflows on one PostgreSQL source share one connection pool per worker, and a polling
source held its connection while the workflow accepted the rows, so a few slow workflows left
the rest waiting until they timed out. A poll now reads its rows and gives the connection back
before delivering them, and only advances its watermark past rows it delivered. The first poll
waits a random part of the interval, at most 10 seconds, so workflows started together spread
out. The source form has a **Max connections** field for the shared pool's size.

Hermod now detects PgBouncer, or any proxy, by comparing the port it dialled with the server's
own, and switches that pool off server-side prepared statements; `pgbouncer=true` is no longer
needed. A CDC source through PgBouncer is tried instead of refused, since PgBouncer 1.23 and
later pass replication through; an older one gets an error that says so.

### Fixed — CDC workflows on one replication slot share its stream instead of fighting over it

A replication slot admits one reader, so a second CDC workflow on the same slot (the default
slot name is shared) waited for good and never got a change; with a long slot name the two even
terminated each other's stream in a loop, because the connection name that tells them apart was
cut off. Workflows on one slot in a worker now share one replication stream: each gets the changes
on its own tables, the publication covers all of their tables, and the slot is confirmed only
past changes every workflow acknowledged. A workflow that stops is held for, up to 24 hours, and
gets what it missed when it starts again. A CDC source whose slot does not exist yet is also no
longer reported as not ready ("cannot scan NULL into *bool").

### Fixed — an admin password reset now lifts a login lockout, and a forged X-Forwarded-For no longer bypasses it

After 5 failed logins a username is locked out for 15 minutes on that client IP. Setting a new
password for the user under **Users** now clears that lockout on every IP (audited), so the user
can sign in with the new password at once instead of waiting or restarting the server. The client
IP used for the lockout and the form rate limit now honours `X-Forwarded-For` only when the
connection comes from a loopback or private address, and takes the rightmost public hop. Before,
the first value was trusted from anyone, so a client could send a new header on every attempt and
never be locked out.

### Added — hermod-agent sends commands, reads UDP, Modbus and USB HID, finds LAN devices and updates itself

A workflow can send a device a command with the new **Agent device sink** (`type: agent`). Only
commands saved on a device with `allow_commands` on are sent, and the agent checks that itself.
A text template fills `{{field}}` placeholders from the message and refuses values with control
characters; a hex template is bytes. The agent returns written, the device's reply within
`reply_timeout_ms`, or the error. A command for an agent that is not connected fails at once and
is not kept, and one that may already have reached the device is not retried. An Approval node
before the sink gates each command on a person. Editors can try a saved command with
`POST /api/agents/{id}/devices/{device}/commands/{name}`, audited with action `command`.

The agent reads three more kinds of device. **UDP**: each datagram is a record, tagged with its
sender, optionally only from listed addresses. **Modbus RTU and TCP**: a register map polled on an
interval, each poll a JSON record; commands write holding registers or coils. **USB HID** on
Linux: a barcode scanner in keyboard mode is grabbed so scans do not type into the desktop, one
record per Enter, or raw reports.

The agent looks for devices announcing themselves over mDNS (`-mdns-services`), and with
`-scan-subnet` for Modbus TCP on port 502 across ranges of at most 4096 addresses. What it finds
is listed for a user to add; nothing is read until they do.

An agent started with `-allow-update` is offered Hermod's own release when it runs an older one.
It downloads that release from GitHub for its own platform, checks it against the release's
`checksums.txt` and that it runs as the offered version, swaps it in, and restarts.
### Added — the RabbitMQ sink publishes to an exchange: direct, topic, fanout or headers

The RabbitMQ queue sink (now **RabbitMQ Queue / Exchange**) asks where each record goes: **a
queue**, as before, or **an exchange**. For an exchange the form offers the four built-in types,
each with a line on how it routes, and shows only the fields that type uses: a routing key for
direct and topic (a template such as `orders.{{.operation}}` sets it per record), headers and
all/any matching for headers, nothing for fanout. A queue is optional with an exchange. When one
is named, Hermod creates it and binds it with a binding key (topic wildcards `*` and `#` go
here), the routing key by default, or binding headers. A summary under the fields says where a
record will go. The exchange is created as durable unless **Create the exchange** is off, in which
case Hermod only checks it exists; the built-in `amq.*` exchanges are never declared.

Every publish is now mandatory and confirmed by the broker. A record no queue received, such as
one sent to an exchange with nothing bound, is a failed write instead of a silent loss. An
exchange or queue that already exists with another type or settings is named in the error. The
sink also recovers when RabbitMQ closes its channel but not the connection (a publish to an
exchange deleted since); before, every later write failed with "channel/connection is not open".
Sinks saved before this keep publishing straight to their queue. Lineage shows the exchange, and
the bound queue joins the sink to the workflow that reads it.

### Added — hermod-agent runs as a service on every desktop and edge platform

`hermod-agent -service install` sets the agent up as a Windows service, a systemd unit (Linux
workstations, edge servers, the Raspberry Pi), a launchd daemon on macOS or an rc.d script on
FreeBSD. It starts at boot and restarts after a crash. Stopping it lets the agent close its
spool, so nothing read is lost. Install needs `-token-file`, since a service cannot read the
installing shell's `$HERMOD_AGENT_TOKEN`. On macOS the data folder now defaults to
`/Library/Application Support/hermod-agent`; on a Windows service the log goes to the Event Log.

Each release attaches `hermod-agent` for Linux (x86-64, ARM64, ARMv7, ARMv6, x86, RISC-V),
Windows (x64, ARM64, x86), macOS (Apple Silicon, Intel), FreeBSD and OpenBSD. CI builds every
one of them on each change. NetBSD is not supported: the serial-port library does not build
there.

### Added — check a DB Lookup's query against the table's indexes, from the Tuning tab

The Tuning tab has a **Lookup queries and indexes** section. **Check lookup queries** plans
each DB Lookup step's query on its PostgreSQL source without running it. It says which index each
table is read through and of what type, or that the table is read whole and why. That covers a
key wrapped in a function such as `TRIM(LOWER(col))`, a leading-wildcard `LIKE`, a JSON search,
a range on a hash-only column, and conditions no index serves. It shows the
`CREATE INDEX CONCURRENTLY` statement that would fix each one, to copy and run. The check runs in
a read-only transaction with a 5 second limit, refuses a query with more than one statement,
works through PgBouncer, and takes an editor (`POST /api/workflows/{id}/insights/lookup-plans`).

### Added — hermod-agent reads serial and LAN devices into workflows

`hermod-agent` is a separate program for the machine next to the hardware (Linux, Raspberry Pi
or Windows). It reads serial devices and devices on the LAN, keeps each reading on its own disk
and sends it to Hermod, which acknowledges it only when every workflow reading that device has
finished with it, so a network outage, a Hermod restart or a stopped workflow loses nothing.
Agents are added to a vhost through `/api/vhosts/{vhost}/agents` with a token shown once and
stored only as a hash; claimed devices and their framing are saved with `PUT /api/agents/{id}`
and reach a connected agent at once; workflows read them with the new **Agent** source
(`type: agent`). The Agents page in the UI follows. See [hermod-agent](docs/hermod-agent.md).

### Fixed — a DB Lookup step failed with `context canceled` when its query got no answer

A DB Lookup had no time limit. A query waiting in PgBouncer's queue for a server connection,
on a lock, or on a connection whose peer had gone held its message for as long as the workflow
ran. Nothing completed, the stall watchdog restarted the workflow after 60 seconds, and every
lookup in flight then failed with `failed to execute lookup query: context canceled`, which
named neither the database nor the wait. The same happened with or without PgBouncer.

A lookup now gives up after 30 seconds, or after its new **Timeout** setting (Advanced tab),
and fails the message with `db_lookup: no answer from the database within <limit>`, so the
node's retry and dead-letter handling applies and the workflow keeps running. The limit covers
getting the source and a connection as well as the query, and a batched lookup's shared query
too, which used to run on a context nothing could cancel. A stop still reports as a stop, not
as a timeout.

### Fixed — a Redis sink with TLS off was told to check its TLS setup

When Redis accepted the connection and closed it without a reply, Test Connection showed
`cannot connect to Redis at <addr>: EOF` followed by a TLS checklist (managed Redis, the TLS
port, the server certificate), even with Use TLS off. The checklist now depends on whether the
sink spoke TLS. With TLS off it says the server hung up on plain commands, which a TLS-only port
(`tls-port` with `port 0`) does, and that a Docker published port with a stopped container or a
proxy with no Redis behind it looks the same. With TLS on (the toggle or a `rediss://` address)
it points at a plain server. Certificate errors keep the TLS checklist.

The EOF itself often hid the real answer. Redis refuses some clients as soon as they connect,
in protected-mode (`DENIED Redis is running in protected mode ...`) or at `maxclients`, and
hangs up. go-redis read that line as the reply to its `HELLO` and reported the EOF or broken
pipe of its next command instead. The Redis client now keeps a refusal that arrives as a
connection's first bytes and reports it in place of that network error, with the matching
checklist (protected-mode, `requirepass`, `bind`; or `maxclients`).

### Fixed — an update installed from the Updates page could not unpack the .deb

On a server installed from the `.deb`, installing an update stopped with `dpkg-deb could not
unpack ... Cannot mkdir: Function not implemented`, and nothing changed. The packaged
`hermod.service` set `RestrictSUIDSGID=yes`, whose seccomp filter answers every `openat2`
call with `ENOSYS`; the `tar` that `dpkg-deb --extract` runs opens each folder with `openat2`.
The unit no longer sets it, and the updater reads the new binary out of the package with
`dpkg-deb --fsys-tarfile` instead of running `tar`. A server still on v1.26.2 or earlier needs
the filter lifted once before it can update itself: see
[docs/updating.md](docs/updating.md#cannot-mkdir-function-not-implemented).

### Fixed — an Exec SQL step could wait forever with nothing running on the database

Before every statement, Exec SQL (and every other step that runs SQL through a database
source's shared pool) checks the pool with a ping. That ping had no time limit and ran on the
engine's own context rather than the message's, so when a pooled connection's peer had gone
without closing it (a firewall or NAT dropping an idle connection, a failover), the ping waited
on a reply that never came. The step never sent its statement, so the database showed no query
and no lock, and neither a workflow restart nor the stuck-step watchdog could reach it. The
check now gives up after 5 seconds and stops when the message's context ends, and a ping that
only ran out of time no longer closes a pool other messages are using. A Postgres pool whose
connection string sets no `connect_timeout` now gets 15 seconds.

### Added — a Timeout on the Exec SQL step

The stuck-step warning says to set a timeout on the step, and Exec SQL had none. It now has a
**Timeout** (step 5 of its form, a duration such as `30s`). It covers getting a connection and
running the statement; when it runs out the statement is cancelled and the message fails, so it
can be retried. Empty keeps the old behaviour: no limit.
### Added — test a flow from its read-only view

The test simulation was only in the editor, so checking how a message would go through a
saved flow meant opening it for editing. The flow's view now has the editor's **Test**
button, with Run simulation, Configure & run and Clear simulation. It runs the same
simulation on the flow as saved, feeds each source its saved sample (or asks for a message
when none has one), and draws the result on the view's canvas: the path taken, each step's
outcome badge, and the summary with replay. Nothing is sent to a sink and the flow is not
changed. Only Editors and Administrators see it, as the server allows only them to simulate.

### Fixed — the first-run log pointed a network install at localhost

On first start Hermod logged `setup_url=http://localhost:4000/setup`, which is useless when
Hermod runs on a server you reach over the network. The API already listens on every
address, so only the message was wrong. It now lists the server's own network addresses
(`setup_url` and `setup_urls`), falls back to its hostname, and uses `localhost` only when
the machine has no other address. A cloud server's public address is not on its interfaces:
open that address, and allow the port in the firewall or security group.

### Fixed — a workflow imported into another vhost shared the original's sink

Exporting a workflow from one vhost and importing it into another on the same server kept the
ids of the original's sources and sinks, and the import wizard defaulted to replacing them. The
imported workflow therefore pointed at the original's own connections: taking the sink out of
the imported workflow and deleting it was refused as "used by workflow" the original, and a
connection given the new vhost on import was moved out from under the original. A source or
sink that is already here in another vhost is now imported as a separate copy, with a new id
and a free name, and replacing it is not offered. The server refuses an import that would
share or move one (`409`), and the wizard moves the workflow's connections along when its vhost
is changed. A copy is a new connection, so its password is typed in the wizard. Workflows
imported before this keep pointing at the original's connections; re-import them, or point
their steps at a new source or sink.

### Fixed — a SQLite sink set up in the form opened no database file

The SQLite sink form saved the file under `db_path`, but the connection reads `path`, so a sink
set up there started with no file to open. The form now writes `path` and requires it before Next.
Sinks already saved with `db_path` keep working: the connection falls back to it, and the form
shows it.
### Added — `.deb` installs update themselves, and a server installs in one command

The Updates page, automatic updates and `hermod --update` now work where Hermod was installed
from the `.deb`. They said "This installation cannot update itself" before. Hermod downloads
the release's `.deb`, checks it against `checksums.txt`, makes sure it is the `hermod` package
and that its binary reports the release's version, installs it with `dpkg`, and restarts into
it. It needs to run as root to do this, as the packaged service and `hermod --service install`
do. The boot guard and rollback work as for a tarball install. A release whose build failed
before uploading its files is no longer offered to an installation that could install it.

Every update now copies a SQLite metadata database first, from the Updates page and from
`hermod --update`, into `backups/` in the config folder (private, newest three kept). If an update
is rolled back, the notice names that copy, because an older version will not start on a schema
the newer one upgraded. For PostgreSQL, MySQL and MongoDB, the install dialog asks you to back the
database up first.

The packages now set Hermod up as a service on a first install: a systemd unit, the data folder
`/var/lib/hermod`, and `/etc/hermod/hermod.env` with a master key generated for that machine.
Hermod is enabled and started on port 4000. An upgrade does not restart Hermod or change its
settings. A unit written earlier by `hermod --service install` takes precedence and is left
alone. `deploy/package/install.sh` installs the newest release's package in one command:
`curl -fsSL https://raw.githubusercontent.com/gsoultan/hermod/main/deploy/package/install.sh | sudo sh`.

### Fixed — v1.25.1 and v1.26.0 were published without binaries or packages

The release build was stopped while compiling, because it built `hermod` and `hermod-edge` for
both architectures at once and ran out of memory. It now builds one at a time.

### Security — the history of received webhooks needed no login

`GET /api/webhooks/requests` answered anyone who could reach the API port with the headers and
body of the last requests every webhook had received. Everything under `/api/webhooks/` is public
so that a sender with no session can deliver, and the history is served from under the same
prefix. It now needs a session, as does `POST /api/webhooks/requests/{id}/replay`. A caller who is
not an administrator sees and replays only the requests of webhooks in the vhosts they may see;
the history of a path whose source was deleted is an administrator's. Delivering to a webhook is
unchanged. **If your API port was reachable by people who should not read webhook payloads, treat
what those webhooks received as disclosed.**

### Security — a vhost was not enforced on a workflow's actions, logs and streams

A user is given the vhosts they may work in. Reading a workflow checked that; most of what acts on
one did not, so an Editor given one vhost could, with a workflow's id, change, start, stop, drain,
rebuild, roll back or delete a workflow in any other, create a workflow in a vhost they were not
given, and read another vhost's health, compliance report, versions and validation. The log
(`GET /api/logs`) and the live streams for logs, status, live messages and the debugger served
every vhost to every session.

- Every route that names a workflow now checks the caller's vhosts before the handler runs, and a
  test fails the build if one is added without the check. A batch that names a workflow outside
  the caller's vhosts is refused whole.
- Creating a workflow, or saving one into another vhost, needs that vhost.
- A user who is not an Administrator reads the log entries of the workflows, sources and sinks in
  their vhosts. Entries about the platform, or about something since deleted, are an
  Administrator's. The `total` returned still counts every entry.
- A stream that names a workflow is refused for another vhost's; a stream of every workflow carries
  only the caller's.
- `PATCH /api/workflows/{id}/status`, `PATCH /api/workflows/{id}/stats`, `POST /api/logs` and
  `POST /api/logs/batch` are where workers report. They took any session, a Viewer's included; they
  now answer a worker or an Administrator. `POST /api/workers/{id}/heartbeat` answers that worker
  or an Administrator.

Administrators and single-vhost installations see no change. `default` remains open to every
user, as before. The dashboard's totals are still counted across vhosts.

### Added — the Transactional SQL sink runs on Oracle and commits together with other databases

The Transactional SQL sink now runs on **Oracle**. Write `RETURNING id` as on PostgreSQL: the sink
adds the `INTO` clause and OUT binds Oracle hands columns back through, and later statements read
`{{name.id}}` (column names come back lower-cased). Guided mode writes Oracle's `MERGE`, followed by
a `SELECT` of the given-back columns, because `MERGE` returns none. A statement that gives columns
back must change exactly one row. Isolation is read committed or serializable. `CALL`, PL/SQL
blocks and DDL are refused, because each can commit on its own. Oracle errors caused by the data,
such as ORA-00001 and ORA-02291, are permanent and go to the dead-letter sink; deadlocks and busy
resources are retried.

On **PostgreSQL, YugabyteDB, MySQL and MariaDB** the sink now implements two-phase commit, so it can
be a member of a transactional group, or a sink node that commits together with other databases.
It follows the PostgreSQL and MySQL sinks: `PREPARE TRANSACTION`, or XA on one dedicated connection,
under the coordinator's identifier, with the same preflight checks. A Transactional SQL sink on
SQL Server, SQLite or Oracle cannot prepare: a sink node that commits together is refused when the
workflow is saved, and a Transaction Group member when the group starts.
Nothing changes for a sink that is not in a group: it still commits each batch on its own. The
MySQL sink's XA checks moved into exported helpers the two share, without changing what they check.

### Added — an editor for the Transactional SQL sink, with a Guided mode that needs no SQL

The Transactional SQL sink now has a form. **Guided** mode, the default for a new sink, takes a
table, an action and which field fills each column, and writes the SQL for the sink's database:
an upsert by default, so a redelivered message updates rows instead of duplicating them. **SQL**
mode edits the statements directly, flags a reference to a statement that runs later, and warns
about `DO NOTHING ... RETURNING` and about plain inserts that a redelivery repeats. **Show SQL**
and **Convert to SQL mode** show and hand over what the steps compile to.

**Test** runs the statements against the database with a sample message, in a transaction that is
always rolled back, and shows what each one bound, returned and changed. A workflow dry run that
reaches the sink now logs what its statements would do, without committing anything; the stored
log line leaves out the bound values and returned rows. Sinks saved before this open in SQL mode
unchanged, and live workflows run exactly as before.

The sink now also refuses, on save and at start, a statement that would end or escape its
transaction: `COMMIT`, `ROLLBACK`, `BEGIN`, `SAVEPOINT`, a change to autocommit, and on MySQL a
`CALL` or `LOCK`, which can commit on their own. Any of them halfway down the list would keep the
parent row when the child then failed.

### Added — the Transactional SQL sink: dependent writes to several tables in one transaction

A new sink, `txsql`, runs an ordered list of `INSERT`, `UPDATE`, `DELETE`, `MERGE` or `SELECT`
statements against one database inside one transaction, and lets a later statement use what an
earlier one returned: `{{order.id}}` from an `INSERT ... RETURNING id`, `OUTPUT inserted.id` on SQL
Server, or the last-insert id on MySQL. `forEach` runs a statement once per element of a list, so
an order and its lines are one message and one transaction. If any statement fails, nothing is
written. A data error is parked in the dead-letter sink with the failing statement's name, while
the rest of the batch commits; a deadlock or lost connection is retried. A variable that resolves
to nothing refuses the message by default (`on_unresolved: null` binds NULL instead), and
`expect: one` refuses an empty `RETURNING`, so a child is never written with a NULL parent. Runs on
PostgreSQL, YugabyteDB, MySQL, MariaDB, SQL Server and SQLite, with live tests against the first
three. See [Transactional SQL sink](docs/transactional-sql-sink.md).

### Security — a Viewer was given every connector's stored credentials

The source and sink lists, and each connector's own page, answered with the config as stored:
database passwords, API keys and tokens, in the clear, to any signed-in user of the vhost. A Viewer
reads connectors and cannot change them, so nothing a Viewer does needs the credential. For a Viewer
each one is now returned as `[REDACTED]`. An empty value and a `{{ }}` reference to a vhost secret
are still shown. Editors and Administrators get the config as before, because the edit form saves
back what it loaded.

### Security — connector credentials were written to the activity log in the clear

Creating or updating a source, a sink or a workflow records the saved object in the activity log
and in the audit log. The object was recorded whole, so a database password, an API key, a
connection string or a node's `apiKey` — encrypted in the table that owns it — was kept as plain
text in `logs.data` and `audit_logs.payload`, returned by `GET /api/logs` and
`GET /api/audit-logs`, and copied into every backup.

Both now keep `[REDACTED]` in place of a credential. A credential is any value whose key the
connector encryption already treats as one, read in snake_case, camelCase or header spelling, plus
`Authorization` and `Cookie` headers. A `{{ }}` reference to a vhost secret is a name and is kept.

Rows written before this change are not rewritten. Rotate any credential saved through the UI
before upgrading if the activity log was readable by someone who should not hold it, or delete the
old rows.

### Security — saved workflows held copies of connection passwords and typed step credentials

Saving a workflow from the editor wrote each source and sink node with a full copy of its
connection, including the database password or API key that is encrypted in the source or sink's
own table. A password, token, auth header or API key typed into an API lookup, Redis lookup or AI
step was stored as plain text. Both were kept in `workflows.nodes` and every workflow version, came
back from `GET /api/workflows/{id}`, and were carried by a workflow export and a promotion. The
editor's last captured sample and test result were stored with each step as well.

A saved source or sink node now holds only its label and type; the engine reads the connection
from its own table. A credential typed into a step is stored as an encrypted vhost secret named
`WF_<workflow>_<step>_<FIELD>`, and the step keeps `{{secret.WF_…}}`, which resolves per message as
any secret reference does. A value that already is a `{{ }}` reference is left as it is. Workflow
versions are stored the same way and no longer carry run state, so a rollback keeps today's status
and counters. Exports and promotions also replace any remaining step credential with `[REDACTED]`.

An export file no longer carries connection credentials either. Each source and sink setting that
holds one (a key the at-rest encryption treats as a credential, or an address with a password in it)
is written as `[REDACTED]`; a `{{secret.…}}` reference is kept. Importing the file where it was
exported fills those from the existing connections with the same id, so nothing has to be typed.
Anywhere else `POST /api/workflows/import` answers `422` with `missing_credentials` (kind, id, name,
field) and writes nothing, and the import wizard shows those fields empty, says the file left them
out, and names each one still needed.

### Added — an optional AI explanation of a workflow's recommendations

Editors can press "Explain in plain words" above a workflow's recommendations to have a language
model say what is going on and which change to make first. It is **off** unless
`HERMOD_ADVISOR_AI_PROVIDER` is set (with `HERMOD_ADVISOR_AI_MODEL`, `HERMOD_ADVISOR_AI_BASE_URL`
and `HERMOD_ADVISOR_AI_API_KEY`, the key as a `{{secret("NAME")}}` reference resolved for the
workflow's vhost). Only the recommendations are sent: their text, their numbers and step names,
never message contents. Each call counts against the vhost's and the workflow's AI budget and is
written to the audit log. The answer is text; it cannot change a workflow or create a proposal.

### Added — each virtual host sets how long it keeps its audit log, workflow versions and approvals

The audit log, the saved versions of every workflow and decided approvals were never purged, so
they grew for as long as Hermod ran. A virtual host now has three limits, set by an Administrator
on its page under **Settings → Virtual hosts** (and with **Default retention** on the list, for the
`default` virtual host):

- **Audit log, days**: entries about the virtual host's workflows, sources and sinks older than
  this are deleted.
- **Workflow versions, per workflow**: only the newest are kept.
- **Approvals, days after the decision**: approved and rejected approvals older than this are
  deleted. One still waiting is always kept.

An empty limit keeps everything, and that is where every virtual host starts: upgrading deletes
nothing until a limit is set. Limits are applied by the hourly retention sweep. The API is
`GET` and `PUT /api/vhosts/{vhost}/retention` with `audit_log_days`, `workflow_versions` and
`approval_days`; reading needs an Editor of the virtual host, saving an Administrator.

Audit entries now record the virtual host they are about (`vhost` in `GET /api/audit-logs`, which
also accepts `?vhost=`). On start, older entries take the virtual host of the workflow, source or
sink they are about. Entries about users and logins, and entries about something since deleted,
belong to no virtual host and are not touched by these limits. A workflow's own **Audit retention**
still applies to the whole audit log as before.

When the log is kept in a separate database from the configuration, older entries cannot be given
a virtual host, and entries written under a virtual host's old name are not carried by a rename;
both are kept rather than purged.

On MongoDB this also fixes the version history itself: a workflow's versions were saved under one
field name and read back under another, so the list was empty and a rollback found nothing.

### Added — performance recommendations for a running workflow

- **The Tuning tab says what to change.** A running workflow's Tuning tab has a Recommendations
  section that ranks what would make it faster or steadier, with the numbers behind each one: the
  step that takes most of the step time, a filter that runs after an expensive step it could run
  before, a sink that stays full or whose breaker keeps opening, a step that keeps failing or is
  stuck, growing source lag, a step that is usually quick and sometimes very slow, a lookup with
  its cache off, and trace sampling switched off. It reads a rolling two-hour window of counters
  and timings held in memory, never message contents, and needs a few minutes of traffic first.
  `GET /api/workflows/{id}/insights` serves the same report.
- **Hermod proposes the fixes it can make; a person approves them.** Turning a lookup's cache on
  and turning trace sampling on have a "Propose this fix" button for editors
  (`POST /api/workflows/{id}/proposals`). The fix waits under Suggested fixes, changes nothing
  until it is approved, and is saved as a workflow version that can be rolled back.
- **An applied fix is measured.** Once the workflow has run for a few minutes since, the proposal
  shows step time per message, failures and throughput before and since, and says whether the
  workflow runs better, worse or the same.

### Changed — deploying a flow takes fewer steps

- **One place for environments.** Settings › Environments is a page with two tabs: Releases, for
  what is sent and waiting, and Setup, for this instance's role, the servers it sends to and the
  rules for what arrives. The Environments tab of Settings › Workspace is gone; old links to it
  open Setup.
- **Roles are set when two servers connect.** An instance nobody has described becomes Staging
  when it connects to another, and the one that allows it becomes Production. A role someone chose
  is kept, and "Pick it yourself" still sets one by hand.
- **A lone administrator is no longer stuck.** Allowing a connection asks who approves what
  arrives. The default is any administrator, including the one allowing it; the old rule, an
  administrator other than the sender, is still one click away. Setup warns when that rule leaves
  nobody who can approve, with a button to let any administrator approve.
- **Connections that travel are not asked to be matched.** A source or sink production does not
  have yet says "Comes with the first release" and counts as ready, so a new server can promote
  right away. One with a credential typed in plain text says "Needs a secret first" and offers to
  move it to a secret there.
- **A shorter Promote dialog.** It opens with one line, such as "Ready. 2 connections are created,
  2 secrets to fill.", and says who approves. Checks show only when one needs attention, and the
  settings of the connections created there fold under "Change settings for Production", with
  readable names such as "Base URL".

### Fixed — the first administrator could not promote a flow

- **Promoting needed an administrator with every vhost listed.** The administrator that first-run
  setup creates has no vhosts listed, because an Administrator has them all, and the promote dialog
  answered "Forbidden: you do not have access to vhost hr" for any flow outside the default vhost.
  Sending a release and moving a credential to a secret failed the same way.
- **The sender was offered an approval production would refuse.** On the sending side, a release
  production wants another administrator to approve showed Approve to the person who sent it and
  counted in their Approvals badge. The sent log now keeps production's rule, and the sender is told
  another administrator approves it.
- **"Up to date" while it waited.** The line under a flow's header said Up to date as soon as a
  version was sent. It now says the version waits for approval there, or was undone there.
- The secrets check no longer says only names are sent while the dialog asks for the values, and
  the texts that pointed at "Settings › Environments" name Settings › Workspace › Environments.

### Added — end-to-end tests for promoting a flow from staging to production

`ui/__tests__/promote/` runs the whole promote path in a browser across two real Hermods, staging on
`localhost` and production on `127.0.0.1`, signed in as the administrator first-run setup created,
with the flow in the vhost `hr`: setting each instance's role, connecting the two by signing in to
production in a popup and by a pairing code (and refusing a wrong one), matching connections, the
line under a flow's header, the promote checks, carried connections and typed secrets, approving
from staging and from production, keeping a flow stopped for a missing secret, rejecting with a
reason, automatic undo of a release that starts failing, who may promote, link and approve, the
Releases lanes, adding a vhost to a connected server, and the limits on guessing pairing codes. CI
runs it as the `e2e-promote` job. The scenarios are listed under D in
[docs/testing/e2e-scenarios.md](docs/testing/e2e-scenarios.md).

### Fixed — a flow promoted before its first edit went out as "v0"

A new flow had no saved version until it was first changed, so promoting it straight away sent "v0":
the line under its header said "v0 waits for approval there", and production's approval card named
the same version that does not exist. A new flow is now saved as version 1 when it is created, as a
sub-flow already was, and its first change is version 2. Version history lists the creation as well.

### Fixed — a Postgres CDC source could deliver its last change again after a clean stop

Postgres sends a transaction as its rows and then a commit record, and on the next start it replays
every transaction that commits beyond the confirmed position. The source hands a row on as soon as
it arrives, so the row could be written and acknowledged, and the workflow stopped, while the commit
record was still unread. The position confirmed on stop was then the row's own, before the commit,
and the next start delivered that transaction a second time. As it stops, the source now reads on to
the commit of the transaction it is inside, for at most a second, and confirms that. It does not
when the transaction has a row that was never handed on: that transaction is replayed whole, as
before.

### Fixed — a list request could ask for the whole table

`?limit=` on the list endpoints went into the query as it came, so one request with a very large
value read an entire table — workflows, logs, audit log, traces — into memory. A page is now at
most 1,000 rows, which is the largest the UI asks for. A client that sent a larger `limit` gets
1,000 rows and pages for the rest.

### Changed — the optimizer no longer changes a sink's batch size by itself

The optimizer raised and lowered a running sink's batch size every 30 seconds. The change never
reached the running writer, which reads its batch size once when it starts, so it had no effect on
throughput while still altering settings nobody had asked it to. It is removed. A sink that stays
full is now a recommendation on the Tuning tab.

### Fixed — a traced line in the editor's live log logged an invalid-markup error

A live log line that carries a trace shows a "Trace" badge after its message. The badge was
rendered inside the message's paragraph, which is invalid HTML, so the browser console collected a
React error for every such line while the log was streaming. The message is now a block container.

### Changed — a workflow whose step reads a missing secret no longer starts

`secret("API_KEY")` for a secret that does not exist evaluated to an empty string, and so did
`env("NAME")`. A header went out as `Authorization: Bearer ` for every message, nothing was logged
and the workflow reported itself healthy. A connector that names a missing secret already failed
when built; a step now fails the same way, before the workflow starts, with the step, the name and
the vhost in the message. Testing the workflow in the editor reports it too.

- A reference with a fallback, `secret("API_KEY", "anonymous")`, starts as before and answers the
  fallback.
- **Upgrading:** a workflow that has been running with a missing secret, sending the empty value,
  will refuse to start after this version. Add the secret to the vhost, or give the reference a
  fallback.
- A secret manager that cannot be reached does not stop a start: that failure says nothing about
  whether the secret exists.

### Fixed — a stuck sink reported its buffer as almost empty

A sink's buffer fill was measured against a 1000-slot channel that at most `MaxInflight` (128 by
default) messages can ever occupy. A completely stuck sink read 12.7% full, or 2.8% while
batching, so the backpressure warning at 80% could not appear. Fill is now measured against what
can actually queue.

### Fixed — a username or vhost name already in use answered with a server error

Creating a user with a username another user already has, renaming a user to
one, or creating a vhost with a name already taken answered 500 and quoted the
database's own constraint error. Each now answers 409 with "Another user is
already named ..." or "Another vhost is already named ...", the same answer
renaming a vhost already gave. Two requests for the same name at the same
instant can still see one of them refused by the store.

### Fixed — Stateful Join and Circuit Breaker were drawn as blank boxes

Both steps are in the editor's palette and run on the engine, but neither canvas had a renderer for
them. React Flow drew its default node instead: a bare box with no name, no icon and no "+" to
connect the next step, and a console warning on every render. The editor and the workflow detail
page now draw them like every other step.

### Security — the dashboard showed any signed-in user every tenant's totals

`/api/dashboard/stats`, `/api/dashboard/history` and the live dashboard stream took the vhost from
the query and did not check it. An Editor or Viewer of one vhost could ask for another, or for all
of them, and read how much the other tenants process, how far behind they are and how often they
fail. A caller who is not an Administrator is now held to their own vhosts:

- naming a vhost that is not theirs answers 403;
- "All virtual hosts" with one vhost shows that vhost, which is all they have;
- "All virtual hosts" with several answers 403 and asks them to pick one, because the dashboard
  totals one vhost or all of them and the total over all of them is not theirs to see.

### Security — the public webhook endpoint, request body limits and FTPS certificates

- **Webhook bodies are bounded.** `/api/webhooks/...` read a body of any size and inflated any
  `Content-Encoding` (zstd, lz4, snappy) without limit, so a kilobyte of zstd could take gigabytes
  of memory. Bodies are now capped at 10 MiB before and after decompression and answered `413`
  past it. Set `HERMOD_WEBHOOK_MAX_BODY_BYTES` to change the cap. GraphQL ingress gets the same
  raw cap.
- **Only authenticated webhook requests are saved for replay.** Every request used to be written
  to `webhook_requests` before its source was found or its credentials checked, so anyone could
  write 50 rows for each path they made up. A request is now saved only for a path a webhook source
  holds, and only after it passed that source's credentials.
- **Saved webhook requests keep no credentials.** `Authorization`, `Cookie`, `X-API-Key` and any
  header whose name says it carries a token, key, secret, password or signature are stored as
  `[redacted]`. Requests saved before this upgrade still hold them; clear old rows if that matters.
- **Every API request body is capped at 16 MiB.** Many handlers, login and the public form
  endpoint among them, decoded bodies with no limit. Handlers with a tighter limit keep it; the
  dataset file upload keeps its 200 MiB. Set `HERMOD_MAX_REQUEST_BODY_BYTES` to change it.
- **The FTP sink checks the FTPS server's certificate.** It used to accept any certificate, so
  anyone in the path could read the login.

### Fixed — Run Preview on a Pipeline step said "unknown transformation type"

A Pipeline step runs its list of transformations in order when the workflow runs, but Run Preview
sent it to the transformer registry, where `pipeline` is not a transformer. The editor showed
`unknown transformation type "pipeline": no transformer is registered under that name` for a step
that works. Preview now runs the pipeline's steps in order, each on the result of the one before,
and shows the message that comes out of the last one; a step that filters the message out shows as
filtered.

Previewing a Merge, a Note or a subflow marker gave the same error. They change nothing in a
message, and the answer now says so.

### Fixed — a step that cannot run answered a preview with "server error"

Run Preview and Test answered HTTP 500 when the step could not run with its settings: a Lua script
that does not parse, a type nothing is registered for, a workflow with no sink. That is the result
of the test, and the settings are the caller's, but 500 is the status for a fault in the server, so
it read as an outage in the logs and on a dashboard. These now answer 422 with the same message.
A preview cut short by its deadline still answers 500.

### Fixed — a random workflow failed for 10 seconds about every eight hours

The optimizer ran a "chaos monkey": with probability 0.001 per 30-second cycle it made every sink
write of one random workflow fail with `simulated engine failure` for 10 seconds, with the retries,
dead letters and alerts that follow. It is gone, along with `Engine.SimulateFailure`, which nothing
else called.

### Fixed — on the Pebble log store, cleanup deleted the new rows and kept the old ones

With `HERMOD_LOG_STORE` on Pebble, the retention sweep for activity logs and for the audit log
removed every row **newer** than the cutoff and kept every older one, and both lists came back
oldest first. The key was meant to sort newest first but was a negative number, which sorts the
other way. Rows are now keyed newest first, a cleanup removes only rows older than the cutoff (as
one range delete, without reading them), and the lists match the SQL stores. Rows written by
earlier releases are moved to the new key once, at startup; on a large log store that first start
takes longer. Rows the old cleanup already removed cannot be brought back. SQL and MongoDB log
stores were not affected.

### Performance — a third fewer allocations per message on a running workflow

Four per-message costs that did no work are gone. Measured with `BenchmarkWorkflowThroughput`
(source, condition, mapping, sink; 8/32/128 columns): allocations per message 58.5/70.3/118.6 →
34.5/46.3/94.4, and bytes allocated −39% (geomean). Throughput on a shared 4-core machine did not
change measurably (+5%, not significant); the gain is less garbage and less GC work.

- Trace context is no longer extracted or injected for messages that carry no `traceparent`,
  which with no tracer installed is every message.
- The registry and state store go on a message's context once, not once per node and per
  transformation.
- A condition node evaluates its settings in place instead of rebuilding its condition list for
  every message (`evaluator.CheckConfigConditions`).
- The per-message scan of a node's settings for secret references returns them untouched when
  there is no reference, instead of re-boxing every value.
- Checking for an attached debugger no longer takes a shared lock before every node when nobody
  is debugging (about 7% of CPU in the benchmark).

The CI allocation budgets (`TestWorkflowAllocationBudget`) are lowered to the new figures.

### Upgrading

- On first start, every stored workflow and workflow version is rewritten as described under
  *saved workflows held copies of connection passwords*: connection copies are dropped and typed
  step credentials move into the workflow's vhost secrets. Take a backup first if you want the old
  rows. A promotion to another instance now asks for those `WF_…` secrets there like any other
  secret reference.
- A workflow exported by this version cannot be imported on another instance until its connection
  passwords are typed in the import wizard (or filled into the file). Files exported by earlier
  versions still carry their passwords and import as before; delete any you have shared.
- An FTP sink with TLS on, pointed at a server with a self-signed or otherwise untrusted
  certificate, now fails to connect. Install a trusted certificate on the server, or tick **Skip
  certificate verification** in the sink (`insecure_skip_verify: "true"`) if the network is trusted.
- A client that sends webhook or API bodies over 10 MiB / 16 MiB gets `413`. Raise
  `HERMOD_WEBHOOK_MAX_BODY_BYTES` or `HERMOD_MAX_REQUEST_BODY_BYTES` if that is expected.

### Fixed — renaming a vhost stopped every workflow in it

A rename restarts each running workflow of the vhost under the new name. The restart built the
workflow's sources and sinks from copies the engine had cached when the workflow first started, still
under the old name, so a connector that reads a vhost secret looked for it under a name that no
longer held it. The restart failed, the workflow showed Stopped, and every retry failed the same way
until the process was restarted.

The worker now drops any cached source or sink whose stored vhost, type or config has changed each
time it syncs, before it restarts anything, so a renamed workflow comes back up on its own within one
sync interval. This also makes a source or sink edited on the control plane take effect on a worker
running in its own process.

### Added — Hermod can check for and install its own updates

Settings → Updates shows the running version and whether a newer release is published, with
Check now and Install. Updates can be automatic (within the running major version), manual (the
default) or off. An install takes a backup when backups are configured, verifies the archive
against the release's `checksums.txt`, runs the new binary before swapping it in atomically,
restarts gracefully, and puts the previous binary back if the new one fails three starts running.
`hermod --check-update`, `--update` and `--rollback` do the same from the command line. Containers
and package installs are told to update the way they were installed. See
[Updating Hermod](docs/updating.md).

### Fixed — an edge left on a renamed switch case was saved and promoted

Before #308, renaming a switch case or router rule left the edges drawn from it on the old name.
The canvas stopped drawing them, but Save kept them, and promotion and import copied them to other
instances. Such an edge never carries a message: a production workflow was found with an edge
labelled `APPROVE` out of a switch whose case is `APPROVED`.

Save, import, promotion and Start now refuse an edge out of a switch or router whose label names
none of its cases or rules (`default` and unlabelled edges are still allowed). The editor removes
such edges when it opens a workflow and says so; the removal is an unsaved change, so saving the
workflow once clears it. A workflow already running is not stopped, but it cannot be started again
until it has been opened and saved.

### Fixed — renaming a vhost left its workflows and users on the old name

Everything a vhost holds is stored under the vhost's name, and a rename changed only the vhost
itself. Its workflows, sources, sinks, users' access, secrets, ML models, scripts, datasets, jobs,
schedules and quotas, AI budget and usage, dead letters and dashboard history all stayed under a
name no vhost had, so they disappeared from the vhost and users lost access to it.

A rename now carries the new name to all of them: in one transaction on the SQL stores, and on
MongoDB in steps that a second save completes if one is cut short. Running workflows restart under
the new name on the worker's next sync. A rename onto a name another vhost has is refused with 409
and changes nothing; renaming to an empty name or `all` is refused with 400 (a vhost that already has
such a name keeps it and stays editable). There is no schema change. Rename only once every node of
a cluster runs this version: a rename on an older node still moves nothing. The edit form says what a rename
moves and shows why one was refused.

Data a rename left behind before this fix is not found automatically, because the old name was not
recorded. Rename the vhost back to its old name, then to the new one again: the first move joins
everything under the old name, the second carries all of it across.

### Fixed — stopping or restarting a workflow under load

Found by a new load test (`TestBranchingWorkflowUnderConcurrentLoad`): Postgres CDC and RabbitMQ
sources, two DB lookups and an HTTP lookup, a parallel split and merge, a switch and a condition
whose branches meet again, Postgres and RabbitMQ sinks, 300 concurrent producers. Without a restart
all 6,000 (and 30,000) records arrived once with the right values. A restart in the middle lost data:

- **The source was closed before the drain.** Messages in flight at a stop were delivered and then
  could not be acknowledged ("rabbitmq channel not connected"), so the broker delivered them again.
  The source now closes after the drain.
- **Postgres CDC confirmed its position only every 10 seconds, and not on stop.** A clean stop
  replayed everything acknowledged since the last update. The final position is now confirmed as
  the stream stops.
- **Postgres CDC confirmed the highest acknowledgement, not the lowest.** Changes are processed in
  parallel and acknowledged out of order, so one fast change confirmed slower ones still in flight,
  and a stop or crash lost them (30 of 3,000 in one restart). The slot now advances only to just
  below the lowest change still unacknowledged. A message left unacknowledged with dead letters off
  now holds the slot until it is redelivered, as `docs/reliability.md` describes, instead of being
  stepped over.
- **A stop that cut one branch of a split short acknowledged the message** because another branch
  had reached its sink, so the cut-off branch never got it. The walk is now refused as a whole and
  the message redelivered.
- A normal stop no longer logs `Node … failed: context canceled`, a merge node's follow-on failure,
  or `Failed to write message to buffer` at ERROR.

After the fixes, restarts at 1,000, 3,000 and 5,000 of 6,000 records lose nothing, write no wrong
value and log no error. Some records are delivered twice across a restart (76 to 526 per run),
which is the at-least-once guarantee; the Postgres sinks' upserts absorb them.
### Added — Metis Decision step

- **Metis Decision** (`metis_decide`, under Advanced Transformations): runs one of a Metis
  project's DMN decision tables on each record and writes the outputs into it, with which rules
  matched and which version of the table decided. Send the whole record or map chosen fields to
  the table's inputs, pin a version, copy the outputs to the top of the record, and choose whether
  a record no rule matches is kept, dropped or failed. New nodes start on chosen fields, and the
  table's key is fixed in the settings: a record cannot pick which table runs on it. Nothing changes on the Metis server, so
  retries and dry runs are safe; Test runs it on the sample record. Redirects are refused, a
  refused sign-in is not retried for 30 seconds, and a decision cannot set Hermod's own
  `_hermod…` fields.

### Changed

- **Node retry stops on a permanent failure.** A step whose error wraps `hermod.ErrPermanent` is
  no longer retried by its `retry` policy; it goes to the dead-letter path at once, as a sink's
  permanent refusal already did.

### Changed — metis-sdk v0.3.1

- The Metis source and sink now build on metis-sdk v0.3.1 (was v0.1.0). Nothing they do changes;
  the newer client is what decision tables, business keys and start-once calls will come from.

### Added — About page

- **About Hermod** (`/about`): the version and build the server is running, and the copyright
  notice from LICENSE — © 2025 Gembit Soultan Shirazi, all rights reserved, under the Hermod
  Proprietary License. Open it from the last row of Settings or from the account menu.

### Added — Sub-flows: editor tools

- **Turn selection into sub-flow**: select steps on the canvas and turn them into a new sub-flow,
  saved as version 1, with a Run sub-flow step pinned to it in their place, wired as they were.
- **Used by**: the Sub-flow input step lists the workflows that run the sub-flow and the version
  each runs, from the new `GET /api/workflows/{id}/callers`.
- **What it runs**: the Run sub-flow step lists the steps of the version it pins, and says when a
  newer version is saved, with a button to move to it.
- **Safe saves**: saving a sub-flow is refused when it would stop a workflow on "Latest saved"
  from starting, naming that workflow and why. Pinned callers are not affected.

### Fixed

- **Debugger**: a breakpoint pause is answerable before it is announced. A resume sent the moment
  the editor heard of a pause could arrive first and be dropped, holding the message for five
  minutes. Announcing a pause no longer races a debugger detaching.

### Changed

- A new sub-flow is saved as version 1 when it is created, so a caller can pin it straight away
  instead of after a second save.

### Added — Sub-flows: reuse one workflow inside others

- **Editor**: a workflow that starts at a new **Sub-flow input** step and ends at one or more
  **Return** steps is a sub-flow. Another workflow runs it with a **Run sub-flow** step, which
  pins a saved version, maps the caller's fields onto the sub-flow's inputs and maps the result
  back. Each named Return is its own way out of the step, and `error` takes a failure the
  sub-flow does not handle.
- **Engine**: the pinned version is spliced into the caller when it starts, so a sub-flow runs in
  the caller's run and acknowledgement. Commit together and the Kafka exactly-once rule are
  checked with the sub-flow's sinks included, and a sink inside a sub-flow keys its writes on the
  caller's idempotency key plus the step's ID. Saving refuses a call that is not pinned, misses a
  required input, calls itself or nests more than five deep.
- **Runs**: the steps inside a sub-flow are listed, named and indented, under the step that ran it.
- **Workers**: a remote worker reads the pinned sub-flow version from the platform; its storage
  adapter answered every version "not found" before.

### Fixed — Lines that split and meet again keep both halves, and a preview stops where it fails

- **Engine**: a node that several lines lead into ran on whichever line's message
  arrived first and dropped the other's work without a word, unless it was a Stateful
  Join. Simulate merged them, so the preview showed a message the workflow never
  produced. Both now merge what every line brought with one shared rule
  (`traversal.MergeData`, honouring the node's `strategy`).
- **Simulate**: a node that failed and still handed back a message sent it on, so the
  nodes after a failure were shown running on its output. Nothing is sent past a failed
  node, as in the live workflow; the nodes after it are reported skipped.
- **Editor**: after a Test run, a node reconfigured or rewired since the run, and every
  node after it, kept feeding the run's old output into Available Fields and the Live
  Preview, so a field renamed upstream stayed listed under its old name and the preview
  ran on the old input. Those steps are now passed over like an unrun node's, and the
  input falls back to the nearest output that still holds.
- **Execute SQL preview**: pinned by tests that the sandbox rolls a write back when a
  later node fails, returns its connection, reports the failure on the failing node, skips
  the nodes after it, and lets the same preview run again at once.

### Added — Connect a model served by mimir-server

A model on a [mimir-server](https://github.com/gsoultan/mimir-server) can be
connected on the Machine Learning page like one on KServe or MLflow, and is
then called from the Predict node, the serving endpoints and the MCP server
the same way, with the same prediction log and drift checks.

- **mimir-server** is the first choice under *Kind of server* in Connect a
  model. It takes the server address and the name of a vhost secret holding
  a `mimir_...` API key; the key never leaves the server side.
- **Fetch models** (`POST /api/vhosts/{vhost}/ml/mimir/models`) lists what the
  key may see, with each model's kind, accuracy and whether it is ready; a
  model that is not ready is listed with the server's reason and cannot be
  picked. Picking one fills the model's id, its inputs from the server's
  columns, its description and the name in Hermod. The id can also be typed.
- Predictions go through the mimir Go SDK (`pkg/ml/inference.BackendMimir`):
  one call per row, by column name, up to four in flight. A label model
  answers with `prediction`, `confidence`, `guesses` and `prediction_id`; a
  number model with `prediction` and `prediction_id`. **Try it with one row**
  draws the guesses as bars.
- A connected model's status badge now says what kind of server it is on.

### Added — A webhook source for mimir-server events

A webhook source whose **Sender** is **mimir-server events** (`"preset":
"mimir"`) takes what a mimir-server's webhook sends: training finished or
failed, a model's accuracy dropping in use, models and users created or
deleted. It checks each delivery's `Mimir-Signature` with the webhook's
`whsec_…` secret, answers a retried delivery (same event id) with
`200 duplicate` without dispatching it again, and keeps only the event types
chosen under **Events**. The event's type and id travel as `mimir_event`
and `mimir_event_id` metadata. See [docs/api-sources.md](docs/api-sources.md).

### Added — Ask a mimir-server's documents, send it a dataset, use it as an AI provider

- **Ask Documents** (*AI → Ask Documents*, `mimir_ask`) asks a
  [mimir-server](https://github.com/gsoultan/mimir-server) document
  collection a question about each record and writes the answer with the
  passages it cites (`{"text", "finished", "sources"}`), or with
  `"mode": "search"` the best passages alone for an AI Prompt to use. The
  key is a vhost secret resolved for the record's vhost.
- **Send to mimir-server**, on a dataset's row on the Machine Learning
  page, copies the dataset to a mimir server as CSV so a model can be
  trained on it there and connected back here. The address and key secret
  of a connected mimir model are offered, the column to predict comes from
  the dataset, and the server's verdict on the rows is shown. Behind it:
  `POST /api/vhosts/{vhost}/ml/datasets/{name}/mimir`.
- **mimir-server** is an AI provider (`"provider": "mimir"`): the AI nodes
  and the agent speak to the server's OpenAI-compatible API, with a
  language model's name or a collection's API name as the model. The base
  URL is the server's address; `/v1` is added.

### Added — Tell a mimir model what really happened, and ask it why

- **Feedback** (*Machine Learning → Feedback*, `ml_feedback`) sends a mimir
  model the real answer to one of its earlier predictions, read from the
  record alongside the `prediction_id` the Predict node wrote, and writes
  `{"right", "prediction_id"}`. The server then shows how often the model is
  right in use. Only a mimir model takes feedback; the others cannot be chosen.
- **Explain each answer** on the Predict node (`"explain": "true"`, mimir
  models only) also asks why: each column's effect on the answer against a
  typical row, written as `explanation` inside the prediction.
- **Why?** in *Try it with one row* asks the same of the row just sent and
  draws each column's effect as a bar. Behind it:
  `POST /api/vhosts/{vhost}/ml/models/{name}/explain`.

### Fixed — An idle deployment no longer writes, scans and remembers things that have not changed

Six places where Hermod spent disk, CPU or memory on work whose result was
already known, each caught by a test that fails on the old behaviour:

- **The five-second stats flusher wrote every workflow's rows whether or not
  they had moved.** `UpdateWorkflowStats` and `UpdateWorkflowStatus` ran for
  every running workflow on every tick: 2N UPDATEs every five seconds for ever
  on an idle worker, each an fsync on SQLite and a dead tuple on PostgreSQL.
  The flusher now remembers what it last stored and writes only a row that
  changed; a refused write is forgotten so the next tick retries it.
- **Audit logs were purged once per workflow, at that workflow's window.**
  `audit_logs` is one table for the deployment, so N workflows meant N
  full-range deletes an hour and the shortest window among them decided what
  every workflow's audit trail kept. One sweep per hour now, at the longest
  window any workflow asks for.
- **The due-message check scanned the whole `suspended_messages` table.** The
  reconciliation loop asks every five seconds, on every worker, for messages
  whose `resume_at` has passed, and the table had no index on that column.
  `idx_suspended_messages_resume_at` (and the same index on MongoDB) turns
  each tick into an index range scan.
- **A deleted workflow left its PII statistics, stall-restart history and
  node-state cache in memory** for the life of the process. The delete
  handlers now call `Registry.ForgetWorkflow`, which removes the traces as
  before and every in-process record keyed by the workflow's ID.
- **A deleted source left its connection pool open**: the `*sql.DB`, its idle
  connections and database/sql's opener goroutine stayed until restart. The
  delete handler now closes it through `Registry.CloseSourcePools`.
- **The alert dedupe map only grew.** Every alert left a `workflow:title`
  entry that enforced a five-minute repeat window and was never removed. Entries
  past the window are now swept, every 256 alerts on a busy service and at least
  once a window on a quiet one.

### Fixed — A flow's read-only view shows that it is running, and what each step is doing

The read-only view drew its own plain step cards and lines and kept nothing of
the flow's status feed but "running" or "stopped", so a running flow looked
exactly like a stopped one: no counts, no moving lines, and no latest record
or eye to open it. The engine was already sending all of it; the view dropped
it. It now fills the same live state the editor reads, from the same feed:

- The note in the canvas's corner says **Live** (with a pulsing dot) while the
  flow runs, **Live data paused · Reconnecting…** when the feed goes quiet, and
  **Stopped · Turn it on to see live data** otherwise, in place of a note that
  only said "Read only".
- Each step shows its counts and errors, the newest record it passed on behind
  the eye (a click opens it in full, record or whole message), and what is
  wrong with it, such as stuck, failing or circuit open: the editor's live
  card lines, shared rather than copied (`nodes/stepLive.tsx`).
- The lines are the editor's live edges: they move only while messages cross
  them, carry the rate, and show recent messages on hover. They cannot be
  edited here, and React Flow's dash that ran on every line of an active flow,
  moving or not, is gone.
- On a phone the flow is laid out by each card's measured height, so cards
  that grow with live data no longer overlap.

### Changed — One layout for a flow, read only or editing, on desktop and phone

The read-only view and the editor of a flow now share one frame: the page's
own gutter, the same header, the tabs and a canvas card. The header is a back
button, the flow's name (a field in the editor) with one line under it for its
state and virtual host, and the page's actions on the right with ⋯ beside
them. The editor no longer runs into the window edge, its name field no longer
stretches across the bar, and its state reads Off, Stopped or Running, the same
words as the view and the flows list.

On the canvas, one control bar in the bottom-left corner holds zoom, Fit and,
in the editor, Tidy up; it replaces React Flow's own buttons and the icons that
crowded the header. Add step and Search steps sit in the top-left corner, Live
logs docks along the bottom of the card, and the editor opens fitted to the
whole flow. Every step is drawn as the same card on both pages: its kind, its
name and one detail line. A source or sink with no label of its own is called
by its connection's name, never by a step id like `n-src`, and the editor no
longer repeats each step's name in a footer.

On a phone the actions move to a bar along the bottom in place of the app's
tabs, the tabs scroll sideways, and the read-only view draws the flow top to
bottom. It opens at the top of the flow at a readable size; a flow with many
branches stays readable and its other branches are a swipe sideways.

- **Step cards.** A step with more than one way out (Condition, Approval, Switch, Router, AI
  Classify, Foreach, Deduplicate) lists its branches in rows at the foot of the card, each with its
  handle level with its name. The names used to float over the card at fixed offsets and ran into
  a long step name. Long names wrap to two lines. A step's counts and warnings (processed, errors,
  failed, circuit breaker, buffer) are one line inside the card instead of bubbles on its edges.
  Notes and AI Agent steps use the same card. Tidy up now spaces steps by the size they are drawn
  at, so a tall step no longer lands on the one below it.
- **Live data on the card.** On a live run each step shows the newest record it passed on, on one
  line in the card, in place of an unlabelled eye icon. Clicking it opens the record in full, with
  a switch to the whole message (id, operation, table, metadata).

### Added — "Every database must get a row" and a view of each transaction's runs

A transaction of sink nodes that commit together has a new switch, **Every
database must get a row**, under its name in each member's "Commit together"
section. Off, as before, a member that got no row for an event is left out of
that event and the others commit. On, an event that produced rows for some
members and not others is refused before anything is written, and parked in the
dead-letter queue with the databases it missed as the reason; without a
dead-letter sink it is not acknowledged. The switch is a setting of the
transaction (`"require_every_member": true` on its member nodes, on when any
member says so) and the editor writes it to every member.

The flow's **Runs** tab now opens with each of its transactions: commit-together
transactions and Transaction Group nodes. For each it shows how many runs
committed, rolled back and were refused for a missing row, how many transactions
the log holds in doubt right now and which databases they wait on, each
database's commits, rollbacks, missing rows and last error, and the latest runs
with the database that ended a failed one. Groups record their runs in the
state store as they write (`twopc-runs/<group>`), so the numbers carry across
restarts and read the same on every worker; `GET /api/workflows/{id}/transactions`
serves them, and reading the log there never writes to it.

### Fixed — A failed batch no longer splits an event's rows

When a batch failed after its retries, the writer retried it one row at a time
to find the bad row. A row written on its own is written in its own
transaction, so through a group that commits together, the PostgreSQL row of an
event could commit while the MySQL row beside it went to the dead-letter queue.
The retry now goes one event at a time: an event's rows are written together or
parked together.

### Added — Sink nodes that commit together

In the editor, a PostgreSQL, YugabyteDB, MySQL or MariaDB sink node has a
"Commit together with other databases" switch at the top of its settings, a
transaction name to join or create, the list of the other members, and a
readiness check with the server's own reasons. Members show the transaction's
name on the canvas.

A workflow can now put different rows in different databases in one transaction.
Each database is its own sink node, and the nodes name the transaction they
commit in (`"transaction"` in the node's config). When the workflow starts, the
sink nodes that share a name become one two-phase group: the row branch X built
for PostgreSQL and the row branch Y built for MySQL leave the engine together
and both commit or neither does. A member with no row for an event is left out
of that event's transaction. A transaction with one member, or a member whose
database cannot prepare a transaction, is refused by node when the workflow is
saved. The stand-alone Transaction Group node, which sends the same rows to
every member, is unchanged. See docs/transactional-sink-groups.md.

### Changed — The rows one event produces for one sink stay together

A workflow can send one event to the same sink more than once: two branches each
build a row, or a fan-out produces several. Those rows used to be queued one by
one, so the sink could get them in different batches. They now travel as one
bundle and always land in the same batch, and the event succeeds or fails as a
whole. Every routed row also records which sink node it came through.

A transactional group uses both: a row that came through one of its member
nodes goes to that member alone, so one event can put different rows in
different databases and still commit them together. A member with no rows in a
batch is left out of that transaction. The stand-alone Transaction Group node is
unchanged: rows that name no member still go to every member.

### Fixed — A workflow could hang when stopped

Stopping a workflow could wait for ever. A message the buffer handed to the
worker pool just as the workflow was stopping could land after the workers had
left, and nothing then counted it out of the in-flight total that stopping waits
on. Workers now stay until their queues are closed, so every message that was
queued is still processed and the count always reaches zero.

### Fixed — The Failover Group form offers your sinks

The primary and fallback pickers were always empty, because neither the Sinks
page nor the workflow editor passed the list of sinks to the form. The form now
fetches the list itself, as the Transactional group form does.

### Fixed — Transactional groups (2PC) can be set up and run from the UI

Running a transactional group end to end, from the Sinks page through a
webhook into PostgreSQL and MariaDB, turned up six things that stopped it
working. All are fixed:

- **The member picker was always empty.** Neither the Sinks page nor the
  workflow editor passed the list of sinks to the form, so it said "No eligible
  sinks" and called every saved member deleted. The form now fetches the list.
- **One failed batch broke the PostgreSQL member until a restart.** The sink
  remembered a table it had created inside a transaction that then rolled back,
  so every later write failed with `relation does not exist`. A table is now
  remembered only once the transaction that created it commits. This also
  affected ordinary PostgreSQL sinks whose first batch failed.
- **A MySQL key column with no type could not create its table.** It was made
  `TEXT PRIMARY KEY`, which MySQL refuses. An untyped key is now `VARCHAR(255)`.
- **Members' secret and env references were not resolved**, so a member whose
  password was a secret could not connect.
- **Test Connection on a group always failed** with "an ID is required". It now
  checks the group without starting it — member count, the transaction log,
  each member's preflight — and names the member at fault.
- **A group with no state store was refused with no hint in the form.** The form
  now shows a "Ready to run" check that names the problem and links to
  Settings, and the error says SQLite is enough for a single server. An
  in-memory state store, which loses the log on restart, is now refused too.

The form itself is shorter: the sinks, the readiness check, then *Database
setup* (only for the databases chosen) and *Advanced* folded away.

### Added — Edge breakpoints stop messages

A breakpoint on a workflow edge now holds a live message on that edge, before
the node it leads to, while the workflow is open in the editor. The edge turns
orange and reads `paused`; hovering it shows the message as it would arrive
and a **Resume** button (and **Resume all** when several are waiting). Other
branches keep moving. Before, the editor stored breakpoints and the engine
ignored them.

- Breakpoints only hold messages while someone is attached to answer them. A
  workflow nobody has open runs straight through, so a forgotten breakpoint
  cannot stall production. A held message is let go after five minutes, or
  when the workflow stops.
- The editor attaches in a breakpoints-only mode
  (`/api/ws/debugger?mode=breakpoints`), so having a workflow open does not
  stop it before every node the way the Debugger tab does. A pause is answered
  by its `pause_id`, so one message held on two edges is two pauses. An editor
  that reconnects is sent the pauses already held.
- Breakpoints are matched by edge ID, so a breakpoint on one of two edges
  between the same nodes no longer applies to both.
- A simulation replay from **Test** stops at an edge with a breakpoint and
  carries on with **Resume**; with reduced motion it goes straight to the first
  breakpoint.
- Breakpoints are read when the workflow starts, so set or clear one and save:
  saving an edge change restarts a running workflow, as it already did.
- The Debugger tab never showed a held message as paused (it read `status`;
  the engine sends `state`), so it never offered Resume. It does now.

### Fixed — Live edges for workflows on remote workers

A workflow running on a remote worker (`--mode=worker --platform-url=…
--worker-guid=…`) now animates its edges in the editor like one running on the
platform. Its edges used to say "no data", because the editor reads status on
the platform and the engine was on the worker. The worker now checks in every
5 seconds with the workflows it runs; for those someone has open the platform
asks for their status, and the worker sends it every second, payload samples
included, to `POST /api/workers/{id}/live-status`. A worker may report only as
itself and only for workflows not pinned to another worker. A worker on a
shared database, without `--platform-url`, still shows "no data".

### Changed — Workflow edges show what is really flowing

An edge on the workflow canvas now moves only while messages cross it, at the
speed they cross it, from source to target. Before, every edge animated all
the time, running or not, and the dashes ran backwards. Each edge has a chip
with its rate (`12/s`). The engine counts each edge by its own ID, so two edges
between the same nodes no longer share one count, and while the editor is
open it sends a status frame every second with the time it was read.

A live run says what is wrong where it is wrong. A failing node draws its
incoming edge in red with its error rate. A node with a message in flight and
nothing finished for 30 seconds (or five times its usual run time) is marked
hung. A stopped sink, an open circuit breaker, a full buffer, a reconnecting
source or sink, and messages held by the debugger are each shown on the node
and listed in a banner at the top of the canvas; clicking an entry jumps to
the node. When the status feed drops, edges stop and say "no data" instead of
showing the last known state.

A simulation from **Test** replays hop by hop, can be paused, stepped and
sped up, and is marked out of date once the graph is changed; edges added
since the run are shown as new. Reduced motion shows the result without
animation.

### Added — an end-to-end suite that tests every page, connector, function and secret

`ui/__tests__/coverage/` is a Playwright suite that drives the real UI against a running Hermod:
every page and its tabs, every palette step and its settings drawer, every source and sink form
(fields, required-field gating, Test Connection, save, edit, delete), every expression function in
Set Fields, If, Switch and Filter, every way a workflow reads a secret or environment value, the
editor's save, version history, clone, delete and turn on/off, and the connectors that can run on
one machine (form, cron, HTTP polling and webhook sources; HTTP, file, SQLite and stdout sinks)
with records really delivered. Its lists are read from the app's own source, so a new connector,
function or page is covered by the next run. CI runs it as the `e2e-coverage` job in three shards.
The scenarios, and which connectors are not run live and why, are in
[docs/testing/e2e-scenarios.md](docs/testing/e2e-scenarios.md).

### Fixed — an If node's Live Preview hid which branch it took

Live Preview of an If or Switch node dropped the branch the engine chose and said the node
"returned the message unchanged", which read as a condition that never held: a condition such as
`array_len(source.users) > 0` looked always false while the engine took the true branch, in the
simulation and in a running workflow alike. The preview now shows "Branch taken" with the branch.
The If, Filter and Switch fields also warn about the two ways a function call really is always
false: a function name that does not exist (`array_length`, with the name probably meant) and a
field written bare inside a call (`array_len(users)`, which reads the text "users"; the field is
`source.users`).

### Fixed — a sample stored as a list of rows broke Preview and Test

When a source's stored sample was a list of rows, the editor used the whole list as the message:
Live Preview read it as `{"0": row}`, so every field sat one level down and a condition such as
`array_len(source.users) > 0` went to the false branch, and the Test simulation sent the list
itself, which the server refused. Both now run on the newest row, as the live sample view does.

### Fixed — a Filter with conditions stored as a list let every record through

A Filter node read its conditions only as the JSON string the editor saves. Conditions stored as a
list, the shape the API and an imported workflow use, were not read, so the node kept every record.
It now reads every stored shape, as If and Switch already did.

### Fixed — list settings written with a space after each comma

Cassandra and ScyllaDB hosts, Kafka brokers, Elasticsearch addresses and SMTP recipients were split
on the comma alone, so `node1:9042, node2:9042`, the form's own example, gave a second host of
" node2:9042" that never resolved. Each entry is now trimmed and empty entries are dropped.

### Fixed — a fresh install offered no virtual host when adding a source or sink

On a new install the only vhost is `default`, which is not stored as a row, so the Virtual host
picker on Add source and Add sink was empty for an administrator and the form could not be
completed. An administrator is now offered `default` alongside every stored vhost.

### Fixed — choosing Salesforce on Add sink showed the error page

The Salesforce sink's fields expected a form object the sink wizard never passes, so selecting
Salesforce threw and the page fell to "Oops! System Interruption". It now takes the config and
setter every other sink form takes, and writes the same keys.

### Fixed — a ClickHouse sink could never leave the connection step

The wizard gated the ClickHouse sink's connection step on Host and Port, but its form writes one
Address (`addr`), which is what the factory reads. Next stayed disabled whatever was typed. It is
now gated on the Address.

### Fixed — the wizard's "Required:" tooltip named fields that were not on the page

For eleven connectors the tooltip on a disabled Next named a field by a different name than the
form shows it, for example "Server URL" for the NATS source's "NATS URL" and "Recipient" for the
SMTP sink's "To". Each now uses the form's own label. The S3 Parquet schema example is also valid
JSON now, so following it no longer leaves the field marked invalid.

### Fixed — new webhook, form, gRPC, cron, HTTP, GraphQL and WebSocket sources logged a React error

These forms rendered their inputs with no value on a new source, then with one after the first
keystroke, which React reports as an input switching from uncontrolled to controlled. They now
start empty instead of undefined.

### Fixed — condition rows had no accessible names

The Field, Operator and Value inputs of each If and Filter condition showed a caption but had no
accessible name: a screen reader read the field by its placeholder and the operator as an unnamed
list. Each is now named by its row ("Condition 1 field", "Condition 1 operator", "Condition 1
value").

### Added — Promote workflows from staging to production

Run one Hermod per environment and promote a tested workflow from staging to
production from the UI. Settings › Environments says what each install is and
links staging to production: enter production's address, then an
administrator there approves by signing in or with a one-time pairing code.
Staging's sources and sinks are matched to production's by name and type, and
the remaining ones are picked once.

**Promote** on a workflow checks it against production (valid, connections
matched and present, secrets and variables present, minimum time on staging),
shows what changes there, and sends it. On production it waits under
**Environments** for an administrator other than the sender, then deploys as a
new version with production's own connections, keeping production's runtime
state, vhost and workspace. A deploy that starts failing within 10 minutes is
rolled back on its own, and any deploy can be rolled back by hand. The rules
are production's to set. Every install shows its environment as a badge in the
header. See [Environments](docs/environments.md).

### Added — Promote per vhost, as one release

Environments are now connected one vhost at a time: staging's `hr` promotes
into production's `hr`, and production creates a vhost it does not have yet
when its administrator allows the connection. A new **Environments** page
replaces Promotions: on staging, a lane per connected vhost lists what changed
since it last went out, and **Promote all ready** sends all of it as one
release, checked first, with anything that cannot land shown and left out in
one click. On production, a release is approved, rejected and undone as a
whole, goes live whole or not at all, and is rolled back whole when one of its
workflows starts failing. Rules can differ per vhost. Older links keep working
for every vhost, and against an older production the workflows are sent one by
one. See [Environments](docs/environments.md).

### Changed — No more dead letter sink: Hermod keeps failed messages itself

A workflow's **Dead Letter Sink** setting is gone. Choosing a sink to park
failed messages in duplicated the Dead Letters page, and a message replayed or
discarded on the page stayed in that sink and could be sent again by a later
drain. In its place is one switch under Reliability Policy, **Keep failed
messages on the Dead Letters page**:

- **On** (the default for a workflow made in the editor): a message that runs
  out of retries is stored by Hermod and shown on the Dead Letters page, then
  acknowledged on its source. If Hermod cannot store it, it is not
  acknowledged and stays on the source.
- **Off**: a failed message is not acknowledged and stays on its source, which
  delivers it again. This is what a workflow with no dead letter sink did.

**Drain DLQ** (command palette: **Replay dead letters**) and **Replay dead
letters on startup** (was "Prioritize DLQ on startup") now replay the
messages waiting on the Dead Letters page, one at a time, each from the node
or sink that failed it. A drain stops after 5 failures in a row; what fails
stays waiting with the attempt in its history. A message is never replayed by
two callers at once.

The canvas no longer draws the dead-letter edges, lineage no longer has a
`dead_letter` relation, and `GET /api/sinks/capabilities/dlq-recovery` is
removed. Retention now removes only replayed and discarded dead letters,
since the page is the only copy of a waiting one.

**Upgrading.** A workflow saved with a dead letter sink (`dead_letter_sink_id`)
reads as having the switch on, in the API, in exports and in imported bundles.
Messages already in that sink are left where they are: Hermod no longer writes
to it or reads from it, so drain them with that system's own tools if you
need them. The sink itself is kept as an ordinary sink.

### Added — Deep learning on little CPU, memory and disk

Networks (`mlp` on the built-in engine, `pytorch_mlp` and `keras_mlp` on the
worker) now cost less to train, store and serve. See
[Deep learning on little CPU, memory and disk](docs/ml.md#deep-learning-on-little-cpu-memory-and-disk).

- **float32.** The built-in network trains and scores in float32, from a
  float32 copy of the rows, instead of float64.
- **int8 weights.** After training, the weights are quantised to int8 (one
  scale per layer on the built-in engine; ONNX Runtime's dynamic
  quantisation on the worker) and checked on the held-back rows: a
  classifier may lose at most 0.5 points of accuracy, a regression may add
  at most 1% to its RMSE. New `params.precision`: `auto` (default, int8
  within tolerance, float32 otherwise), `float32` or `int8`.
- **Threads.** New `params.threads` (0 to 256, default every CPU but one),
  capped by `HERMOD_ML_BUILTIN_THREADS` or the worker's new
  `HERMOD_ML_TRAIN_THREADS`. The built-in engine trains the same network for
  any thread count. The worker scores each model on
  `HERMOD_ML_SERVE_THREADS` ONNX Runtime threads (default 1).
- **Text columns.** The worker's networks one-hot encode the 100 most
  frequent values of a text column, as the built-in engine does.
- **Recorded.** A network's version has `efficiency`: the precision asked
  for and kept, the threads, and both scores. Versions trained before score
  exactly as they did.
- The console's deep-learning parameters have **Weights** and **Training
  threads** fields.

Measured with `ml/bench/gomlp` (generated table of 40 columns, one run each,
on a shared 4-CPU VM under load, so times carry several percent of noise):

| Built-in `mlp` | 200,000 rows, before | after | 1,000,000 rows, before | after |
|---|---|---|---|---|
| Training CPU | 38.8 s | 29.7 s | 161.2 s | 113.9 s |
| Peak resident memory | 171 MB | 157 MB | 814 MB | 755 MB |
| Saved model | 186,084 B | 21,761 B | 183,459 B | 22,171 B |
| Scoring one row, p50 | 8.7 µs | 5.0 µs | 6.9 µs | 4.7 µs |
| Test accuracy | 0.8293 | 0.8294 | 0.8362 | 0.8360 |

On the worker (`ml/bench/worker_deep.py serve`, default network shape) the
top-100 cap took the graph from 2,582 inputs and 689,498 B to 282 inputs and
86,144 B (28,459 B as int8), and batch scoring from 50,595 to 324,125 rows/s.
PyTorch training on the worker was not measured.

### Added — Price tier, channel, region, returns and quotes in recommendations

- A recommendation scenario's customers table can now name each customer's
  **Price tier**, **Channel** and **Region** (`customers.price_tier`,
  `channel`, `region`, all optional). Each one joins the peer key next to the
  category and size, nearby peers included, so customers are compared only
  with those on the same price list, in the same channel and region. Every
  list of customers carries them, `for` takes `price_tier`, `channel` and
  `region` to keep a list to one of each (REST, MCP, `ScenarioSubject` over
  gRPC, the Predict node's `priceTier`, `channel` and `region`, and **Try
  it**), and **Build recommendations** writes them when the target table has
  the columns.
- A new optional **Returns** role (customer, product, date, quantity): a
  product a customer sent back 50% or more of is no longer offered to it,
  and counts half in that product's audience. The evaluation reports
  `returns`.
- A new optional **Quotes** role (customer, product, date, outcome, reason):
  a quote lost within 90 days keeps the product from that customer in its
  products and the product's audience; one neither lost nor ordered since is
  offered a little higher with the reason `quoted`, "Quoted on 2026-09-20,
  not ordered yet". Won quotes do not count as purchases: peers and the
  collaborative filter read only orders.
- A version now keeps `near_km`, `near_peers` and `new_days`, and training
  it again in the console reuses them. The training wizard asks **New
  products: launched within N days** (60 by default, 1 to 365) when the
  products have launch dates.
- Models trained without the new columns and roles, or before them, train
  and answer byte-for-byte as before; the proto change is additive.
- [Recommendation cases](docs/ml-recommendation-cases.md): three worked
  examples on larger synthetic businesses (a consumer goods distributor with
  300 outlets in three cities, an industrial supplier on contract price
  tiers, a pharmacy chain with brands out of stock), each with the tables to
  map, every scenario trained, example calls and the answers they returned.
  `ml/worker/tests/cases.py` generates the data (a 12-row sample of each
  table is in `ml/examples/recommendation-cases/`), and tests train every
  scenario on each case.

### Added — Dataset analysis and Parquet upload

Every dataset on the Machine Learning page's **Data** tab has an **Analyze**
button. It says in plain words what the data holds; which models it suits
(predict a category, predict a number, recommendations), with a **Train this
model** button that opens training with the dataset and column filled in;
and what to fix before training, worst first, each with how: empty and
mostly empty columns, constant columns, duplicate rows, ID-like columns,
high-cardinality text, unusual values, skewed numbers, a dominant answer,
future dates and near-copy columns. Per column it shows the kind, gaps,
distinct values, numbers (range, median, average, middle half), top values
with their shares, dates per month and a small chart; it also lists the
number columns that move together. A big dataset is measured on 50,000 rows
spread over all of it, and the dialog says so.

- **Parquet upload.** Datasets can be uploaded as Parquet as well as CSV and
  Excel, on the built-in engine and the hermod-ml worker, with the same size
  limit and quotas. Nested columns are refused with the column's name.
- **Getting started** has a **Check your data** step between getting data
  and training, which analyzes the newest dataset.
- **API.** `GET /api/vhosts/{vhost}/ml/datasets/{name}/profile`; both engines
  serve `GET /v1/datasets/{vhost}/{name}/sample?rows=N`. A hermod-ml worker
  from before this release answers the analysis with `501`: update it.

### Added — Worked cases for classification, regression, forecasting, fraud and neural networks

[docs/ml-cases.md](docs/ml-cases.md) takes six business problems from data
to a model in use, on realistic, messy data: late payment risk (yes/no, 15%
late), ticket routing (six teams), delivery time (a skewed number with
outliers), a weekly demand forecast per product and warehouse, card fraud
(1% fraud) and a neural network on 80,000 account-quarters. Each says which
columns to keep and which to drop and why (IDs, dates as text, and leaks,
including those the pre-flight check cannot see), which algorithm and
engine to pick, the metrics and baseline Hermod reported, how to read them,
and how to call the model over REST, gRPC, MCP and the Predict node, with
requests and answers from real runs.

- **Generators.** `ml/examples/cases/<case>.py` (numpy and pandas) writes
  each case's CSV at any size from a fixed seed; a sample of about 1,300 rows
  of five of them is kept in `ml/examples/cases/samples/`.
- **Tests.** `pkg/ml/builtin/cases_test.go` trains each case on the
  built-in engine from its uploaded CSV and asserts the pre-flight check's
  column roles and a margin over the baseline (on the samples; on full-size
  files with `HERMOD_ML_CASES_DIR`). `ml/worker/tests/test_cases.py` checks
  the generators are deterministic and the samples current, and trains card
  fraud with `xgboost`, late payment with Auto and account spend with
  `keras_mlp` (skipped without the `-dl` libraries) on the worker.

### Added — Product details in recommendations

A recommendation scenario's products table can now name each product's
**brand**, **subcategory**, **pack size** and **unit**, **launch date** and
**end date**, **stock** and a **substitute**. All are optional; the console
guesses them from the column names, and the data guide says what each adds
and what it needs.

- **Brand affinity.** A customer that spends 20% or more on a brand is
  offered more of it, with the reason "Buys a lot of Sedaap (62% of spend)".
- **Subcategory.** New products find their buyers by subcategory, and
  similar products of the same subcategory or brand rank higher ("Same
  subcategory (Instant noodles)").
- **Lifecycle.** Products past their end date are never recommended.
  Products launched within the last 60 days (`new_days` on the training, 1
  to 365) are offered to the customers who buy their brand or subcategory,
  with the reason "New, launched 2026-09-15", and reach an audience before
  they have sales.
- **Stock and substitutes.** A product out of stock is not recommended; its
  substitute is offered in its place ("Instead of Noodles 40 (out of
  stock)"). Stock is as of training, and a call can give today's stock in
  `stock` (REST, MCP and gRPC `RecommendScenarioRequest.stock`).
- **Suggested quantity.** With a pack size, a product the customer has
  bought before carries `suggested_qty` and `suggested_text` in whole packs,
  "3 cartons (40 pcs)", from its usual quantity per order.
- Products carry `brand`, `subcategory`, `unit` and `pack_size` in their
  `fields` across REST, MCP, gRPC, the Predict node and builds. Lists of
  products can be kept to one `brand` and `subcategory` (`for.brand` and
  `for.subcategory`; `ScenarioSubject.brand` and `subcategory` in gRPC,
  additive fields; **Brand** and **Subcategory** in **Try it** and the
  Predict node). A build table may add `brand`, `subcategory` and
  `suggested_qty` columns, and the Build recommendations node emits them.

A model trained without product details answers exactly as before: training
the same data on this release and the last gives byte-identical artifacts,
metrics and samples for every scenario. See
[docs/ml.md, "Product details"](docs/ml.md#training-a-scenario).

### Added — Customer category, size and nearby customers in recommendations

A recommendation scenario's customers table can now name each customer's
**Customer category** (`customers.segment`, the column it always had) and a
new optional **Customer size**: a label (small, medium, large or your own) or
a number such as headcount or revenue, which training cuts into small,
medium and large at its tertiles and keeps the cut points with the version.

- **Products to offer** and **Who will want this product** add a peer share:
  what other customers of the same category and size buy. It counts twice
  as much for a customer with fewer than 3 orders, so a new customer is
  offered what customers like it buy, and a customer's products also take its
  peers' most bought. Reasons read "Bought by 12 of 40 Retail · large
  customers". The share is part of the evaluated lists, and the evaluation
  reports `peer_groups` and `nearby_customers`.
- With customer coordinates, the peers are the **nearby** customers of the
  same category and size: the 20 nearest within 5 km by default (`near_km`,
  0.1 to 500, and `near_peers`, 3 to 200, on the training; **Nearby
  customers within** in the console). Reasons read "Bought by 7 of 12
  Minimarket customers within 5 km", and a customer's products answer carries
  a `summary` such as "Minimarket customers within 5 km buy: A, B, C" (REST,
  MCP, and `ScenarioResult.summary` over gRPC), shown in **Try it**. A
  customer without coordinates, or with too few peers nearby, uses its whole
  category and size group.
- Every list of customers carries each customer's `segment` and `size` in
  its fields, and `for` takes optional `segment` and `size` to keep a visit
  plan, a reorder list or an audience to one category and size (REST, MCP,
  `ScenarioSubject.segment`/`size` over gRPC, and the Predict node).
- **Build recommendations** writes `segment` and `size` columns when the
  target table has them.
- Models trained before this, or without a category or size, answer exactly
  as before. The proto change is additive.

### Added — Dead-letter alerts by email and Telegram

Dead-letter alerts no longer need Panmail. Settings › Connectivity now has
**Email every dead-lettered message** on the SMTP card, which mails the same
per-workflow digest to the Default Recipient through your own SMTP server, and
**Send every dead-lettered message to Telegram** on the Telegram card, which
sends a shorter message (the error and up to 5 of the messages, kept under
Telegram's 4096-character limit) to the Default Chat ID. Each channel is turned
on separately, and one failing does not stop the others. **Leave message
contents out of email and Telegram alerts** sends the workflow, node and error
only; Panmail's own **Leave message contents out** also covers both.

### Added — Dead letters page

**Dead Letters** in the sidebar lists every message a workflow parked after
its retries ran out. Hermod keeps each dead letter itself: the workflow, the
node or sink that failed it, the error, the payload (up to 256 KB), the
metadata and the row as it was before.

- Summary cards: how many are waiting, how many were parked in the last
  24 hours, the most common error, and how many were replayed this week.
- Filters by workflow, failing node or sink, time and status, a search over
  the error and message id, and pages of 25.
- A side panel per message with its payload, before and after, metadata
  and history.
- **Replay** sends a message again from the node that failed it (or the
  sink that refused it). **Edit and replay** lets you fix the payload first,
  shows which fields changed, can start from the beginning of the workflow
  instead, and can test the replay first to show what each node would
  produce without writing anything. A replay that fails again leaves the
  message waiting, with the attempt in its history.
- **Discard** and **Export** (CSV) work on one message or a selection.
  Replay and discard need the Editor role. Everything is limited to the
  vhosts you can see.

Replayed and discarded dead letters are kept for 30 days
(`HERMOD_DEAD_LETTER_RETENTION`, a Go duration); waiting ones are kept until
they are replayed or discarded. The Panmail dead-letter mail now links to this
page, filtered to the workflow.

### Added — Dead letters mailed through Panmail

A message that lands in the dead-letter queue can now be seen in your inbox.
Settings → Connectivity has a **Panmail** channel (gateway, API key, provider,
from, to), and with **Mail every dead-lettered message** on, Hermod mails what
each workflow parked:

- the workflow, the node or sink that gave up, the error and when;
- the message itself, as indented JSON, up to 10 messages and 4 KB each, with
  a count of the rest;
- a link to the Dead letters page, filtered to the workflow.

Mail is batched per workflow: the first dead letter opens a one-minute window
and the window is one mail, so a burst of failures cannot flood an inbox.
Shutdown sends any window still open. **Leave message contents out** keeps the
payload out of mail for workflows that carry personal data. Panmail fields take
`{{secret.NAME}}` and `{{env.NAME}}`, resolved from the global secret manager
only, so a vhost secret cannot redirect the alert gateway or its key. Panmail is
also an ordinary alert channel and is part of Send Test Notification.

### Changed — Panmail on panmail-sdk 0.1.1: allowed senders, not allowed domains

Hermod moves from panmail-sdk `v0.1.0` to `v0.1.1`. The Panmail gateway
replaced a provider's `allowed_domains` with `allowed_senders`, where each
entry is an exact address (`billing@example.com`) or a whole domain
(`*@example.com`), and the SDK now reads only the new field. The **Panmail
Providers** node follows it:

- each provider gains `allowedSenders`, the list as the gateway gives it;
- `fromDomains` is the whole-domain entries, so `*@example.com` gives
  `example.com`; an exact address grants no domain;
- `fromEmails` is each exact address as it stands, plus the From mailbox at
  each whole domain, in the gateway's order, and `fromEmail` is the first;
- `allowedDomains` is kept for workflows that read it and now carries the same
  domains as `fromDomains`.

A gateway too old to send `allowedSenders` now gives every provider empty
lists, so upgrade the gateway alongside Hermod. The panmail sink and the
Panmail alert channel send exactly as before.

### Changed — One way to write a secret: `{{secret.NAME}}` and `{{env.NAME}}`

Secrets and server variables are now written the same way in every source,
transformation and sink setting, and they sit next to record fields:

| What | Write | Example |
| --- | --- | --- |
| A record field | `{{.path}}` | `{{.after.email}}` |
| A vhost secret | `{{secret.NAME}}` | `{{secret.PANMAIL_GATEWAYURL}}` |
| A server variable (`HERMOD_ENV_NAME`) | `{{env.NAME}}` | `https://{{env.MAIL_HOST}}/` |
| Inside a function | `secret.NAME`, `env.NAME` | `{{concat("Bearer ", secret.API_KEY)}}` |

No leading dot means a secret or a variable. A leading dot means the record, so
`{{.secret.NAME}}` is a field of the message and never a secret. The insert
buttons, the value builder and the help text all write the new spelling. The
older `{{secret("NAME")}}`, `{{secret:NAME}}`, `{{env("NAME", "fallback")}}`
and the bare `secret:NAME` keep working, so no saved workflow needs to change.
A Set Fields value that is exactly `secret.NAME` or `env.NAME`, or an unquoted
function argument of that shape, is now read as that reference; to keep it as
plain text, quote it (`"env.staging"`).

### Fixed — Test connection did not read the vhost's secrets

Test connection, database and table discovery, sampling and queries on a source
or sink dropped the vhost the form sent. A setting that used a vhost secret
(a Panmail gateway at `{{secret("PANMAIL_GATEWAYURL")}}`, or a RabbitMQ password
holding `dev@1234`) failed the test with an unresolved reference, even though
the same sink or source runs fine. They now resolve for the connector's vhost,
and a caller without access to that vhost is refused.

### Fixed — The Panmail form treated a secret as a per-message gateway

A gateway URL or API key that was only a secret reference showed the "the row
decides where a credential is sent" warning and required Allowed gateway hosts.
A secret is resolved once, when the sink connects, so neither is asked for now.
A value that also uses a record field (`https://{{.tenant}}.{{secret.DOMAIN}}`)
still needs the allowlist.

### Added — Customers likely to buy in the next N days

A **When will they buy again** (`reorder`) model now answers "which customers
will buy our products in the next 2 weeks, or month": a call with
`within_days` (1 to 366) lists the customers whose expected next order falls
in that window from today, one row per customer with its `due_date`, the
products it is due for and the reasons. Customers whose date has already
passed are kept and marked `overdue`. The list is ranked by how likely each
customer is to order (long-lapsed customers last), then by the soonest date.
A call without `within_days` answers as before.

- Ask it for everyone (`"for": {"all_customers": true}`), a salesman's
  customers, one customer or a batch, or a product (`"for": {"product"}`:
  the customers who buy it again and again, by when each will buy it next).
- The window is applied in Hermod's in-process answer, so REST (editor and
  serving routes), gRPC (`within_days`, `ScenarioSubject.all_customers`,
  `ScenarioPick.overdue` and `products`, new message `DueProduct`; additive
  fields only), the MCP `recommend_<model>` tool, the **Predict** node
  (`withinDays`; a reorder model can be asked for a salesman, a customer or a
  product) and builds all give the same list.
- **Build recommendations** (API and the **Build Recommendations** node)
  take `within_days` / `withinDays`, and write a reorder row's due date to a
  `due_date` column when the target table has one. The column is optional: a
  table without it keeps working.
- The worker keeps a reorder model's products and each customer's rhythm of
  buying each one, so the products a customer is due for have their own
  dates. A reorder model trained before this release still answers windows
  for its customers, without products; asking it for a product is a 400 that
  says to train it again.
- In the console, **Try it** on a reorder model asks who (everyone, a
  salesman's customers, a product's buyers or one customer) and when
  (2 weeks, 1 month, a custom number of days, or any time) and lists the
  customers with their expected date, "Overdue since …", the products due
  and why; the build dialog can keep only the customers due within some days.
- **What data do I need?** under every card of **Train a model** (predict a
  category, predict a number, recommend items to people, and each of the
  five recommendation questions) opens a plain-language guide: the question
  it answers, the columns it needs and the ones that make it better, the
  amounts training requires and the ones it recommends, a small example with
  CSV templates, a query for a database, and common mistakes. For **When will
  they buy again** it explains the usual gap, due date, overdue, the next N
  days, and that a product needs two different purchase days to get a date.
- The dialog checks the chosen dataset against that guide as you go: columns
  chosen, column types and the amounts (rows with an answer; or customers,
  order lines, orders per customer and months of history from the data
  health check), each green, amber or red with a fix. Only red stops **Next**
  or **Train**, and the button says why.
- **Upload a file** and **From a database** ask what the dataset is for and
  show the columns it should have, the CSV template or an example query
  (with a smaller one-row-per-customer-product-day version for big tables),
  and the limits: 1,000,000 rows per read unless you set more, the vhost's
  quotas, rows read 1,000 at a time, the built-in engine's
  `HERMOD_ML_BUILTIN_MAX_ROWS` sample for prediction models, and its
  256 MB-per-piece storage (which a database read never reaches).
- The guide, the checklist and the guides in `docs/ml.md` and
  `docs/ml-recommendations-data-guide.md` come from one file
  (`ui/src/lib/mlDataGuide.ts`); a test reads every amount back from the Go
  and Python code that enforces it and keeps the docs in step.

### Added — secret and env references in every source, sink and node setting

Every setting of every source, sink and transformation now takes secret and
env references, anywhere in the value. For example, a DSN can be
`postgres://app:{{secret:DB_PASS}}@{{env:PG_HOST}}:5432/app`. Each text and
password input in those forms has a key button that inserts one of the vhost's
secrets, or a server environment variable, at the cursor.

- **Spellings:** `{{secret:NAME}}`, `{{secret("NAME")}}`, `{{env:NAME}}` and
  `{{env("NAME")}}`, each with an optional fallback, plus the bare
  `secret:NAME` connectors already read. Before this, a connector resolved only
  a whole-value `secret:NAME`, and a transformation resolved no secrets except
  in its templated fields.
- **Env** reads `HERMOD_ENV_<NAME>` on the Hermod server, after the secret
  manager. `env()` in expressions reads the same.
- **When:** sources and sinks resolve once, at connect time, for their vhost.
  Workflow nodes resolve per message, for the workflow's vhost. SQL templates
  keep binding their tokens as parameters.
- **Missing references:** a connector or a node whose reference resolves to
  nothing fails with an error that names the setting and the reference.
  Previously the token was used as written, or as empty.
- **Fixed paths:** health pings, DB Lookup on MongoDB, and webhook and GraphQL
  API keys now resolve secret references too. A webhook key of `secret:NAME`
  was compared as that literal text.

### Security — `${NAME}` in connector settings reads only HERMOD_ENV_ variables

`${NAME}` in a source or sink setting read any variable of the Hermod
process. Anyone who could edit a workflow could send `${HERMOD_JWT_SECRET}`
to a host of their choosing through Test connection. It now reads
`HERMOD_ENV_NAME` only. **Upgrading:** rename the variables your connectors
use to `HERMOD_ENV_<NAME>`, or set `HERMOD_ENV_ALLOW_ANY=true` for one release
while you do. Hermod's own config file is unaffected.

### Changed — one value input: fields, secrets and nested functions everywhere

Value inputs in the workflow editor now share one design. Every input whose
value the engine resolves per message offers, from inside the box, the
record's fields, the vhost's secrets, the function library, and a new
**builder** that composes a value as slots (text, a field, a secret, or a
function whose arguments are slots again), so functions nest to any depth:
`{{upper(trim(coalesce(source.nickname, source.first_name, "friend")))}}`.
Each edit is saved in the spelling the engine already reads, so saved
workflows keep their shape.

- **Switch** builds both sides with the builder: a case can nest functions
  and compare against a secret.
- **API Lookup**: URL, header and query values, username, password and token
  take fields, secrets and functions; password and token are hidden until
  revealed. The body's insert menu offers secrets and functions too.
- **AI prompt, AI embed, AI retrieve and Panmail providers** use the same
  input. DB Lookup's SQL template and filter no longer offer secrets: every
  token there is bound as a parameter by path, so a secret bound NULL. **AI prompt's system instructions are now templated like the
  prompt**, so `{{.field}}` and `{{secret("X")}}` resolve there.
- Inputs that decide where a credential goes (gateway URLs, API keys, a
  pgvector connection string, MCP server URL and headers) offer secrets only,
  since record data must never choose them.

### Added — a from email on each Panmail provider

The **Panmail Providers** node has a new **From mailbox** setting (default
`noreply`) and writes `fromEmail` and `fromEmails` on each provider: that
mailbox at each of its `fromDomains`, so `noreply` on a provider allowed
`example.com` gives `noreply@example.com`. `fromEmail` is the first, or empty
when the provider has no allowed domains. The gateway stores no From address,
so the mailbox is what the node is told; a value that cannot stand before an
`@` stops the node with an error that names it.

### Added — the domains each Panmail provider may send From

The **Panmail Providers** node now also writes `fromDomains` on each provider:
its allowed domains, trimmed, lower-cased, without a leading `@` and without
repeats. The gateway returns no From address for a provider, so none is made
up; a workflow picks its sender address from these domains.

### Changed — panmail sink on panmail-sdk 0.1.0, with gateway idempotency keys

The panmail sink moves from panmail-sdk `v0.1.0-rc.3` to the stable `v0.1.0`.
With **Suppress duplicate sends** on, the key the sink claims locally is now
also sent as the gateway's idempotency key, so a gateway at v2.0.0 or later
answers a repeat with the message it already took instead of queueing a
second copy. A key template that renders something the gateway would refuse
(more than 255 characters, or anything but printable ASCII) still guards the
local claim and is simply not forwarded. The new **Transport retries** setting
(`transport_retries`) asks the gateway again under the same key when a send's
outcome is unknown; leave it at 0 for a gateway older than v2.0.0, which
ignores the key.

### Added — Built-in Go ML engine: train models with no hermod-ml worker

Hermod now trains machine-learning models itself. Its built-in engine (pure
Go, in the Hermod process) is always in force; with no worker configured the
worker status says `"source": "builtin"`: upload a dataset, train, go live and
serve with nothing else running. It trains `auto` (quick, balanced, best),
ridge/logistic `linear`, `random_forest`, `gradient_boosting`, a small neural
network `mlp` (**Neural network (built-in)**, tuned with the same hidden
layers, epochs, batch size, learning rate and patience as the worker's), and
recommendations (`als`, `item_similarity`, `auto`). It reads files, prepares
features and names metrics as the worker does, repeats exactly for a seed,
bounds its memory and CPU, and is cancelled by `HERMOD_ML_TRAIN_TIMEOUT`.
Models are scored in-process; a recommender writes the same `model.rec` the
worker does.

The hermod-ml worker stays the way to TensorFlow, PyTorch, Keras, XGBoost,
extra trees, histogram gradient boosting, custom training scripts,
recommendation scenarios and version export/import, and runs beside the
built-in engine rather than replacing it: connecting or disconnecting the
worker never breaks a model. Each version is served by the engine that
trained it (built-in versions are numbered `b1`, `b2`, …, and versions say
`"engine": "builtin"` or `"worker"`); built-in algorithms train in-process
even with a worker connected, while `auto` (with a worker), the worker's own
algorithms, scripts and scenarios train on the worker, which is sent the
dataset's rows first. Without the worker, only models whose live version the
worker trained are refused, with `503` saying they need the hermod-ml worker.
The worker status reports both engines under `engines`.

The built-in engine keeps its datasets and versions in Hermod's metadata
database (SQLite, PostgreSQL or MongoDB; new `ml_blobs` table or collection,
256 MB per blob), so every replica serves every model and nothing depends on
a server's disk. Rolling back to a binary without the table leaves it unused.

Without a worker, the worker-only algorithms stay in the console's pickers,
off, with **Needs the hermod-ml worker.**, and the API answers `503` with the
same reason. Getting started's first step becomes **Optional: connect the
hermod-ml worker for TensorFlow/PyTorch**, done once a worker answers.
Settings: `HERMOD_ML_BUILTIN` (`false` turns it off), `HERMOD_ML_BUILTIN_DIR`
(only for a store that cannot keep the data), `HERMOD_ML_BUILTIN_MAX_TRAININGS`,
`HERMOD_ML_BUILTIN_MAX_ROWS`, `HERMOD_ML_BUILTIN_THREADS`. See
[Machine learning: the built-in engine](docs/ml.md#the-built-in-engine),
including where it deliberately differs from the worker.

### Changed — Machine Learning page with a Getting started guide

The sidebar link **Models** is now **Machine Learning** (same page, same
`/ml/models` address, still for Editors and Administrators). The page opens
with **Getting started**: four steps — connect the training worker, add your
data, train a model, use it — each marked done or to do for the vhost, with
one button that moves it on. The guide can be hidden once every step is done.

**The training worker connects from the console, with no environment
variables and no restart.** The setup guide is three numbered steps: run the
worker (one command to copy for Docker, Docker Compose or Helm, with a
**Generate token** button that puts the same token in the command and the
form, and a **Deep learning** switch for the TensorFlow/PyTorch `-dl` image,
tagged to match Hermod's release); paste its address and token (with a
reminder that inside Docker `localhost` is Hermod's own container); then
**Test connection**, which says in plain words whether the worker answered,
refused the token, was not there, or was something else, and whether it has
deep learning, and **Save**. Saving takes effect at once for training,
datasets, the Collect Dataset sink and Getting started; another Hermod process
on the same database follows within 15 seconds. Only Administrators connect
it; others are told whom to ask. The token is stored encrypted with the
master key, re-encrypted on key rotation, and never sent back to the browser.
`HERMOD_ML_WORKER_URL`, when set, still wins, and the console shows it
read-only as set by the server's environment. New routes, Administrators only:
`GET`/`PUT /api/ml/worker/connection` and `POST
/api/ml/worker/connection/test`; `GET /api/ml/worker` also says the worker's
`source`.

`scripts/install-hermod-ml.sh` installs the worker in one command: it checks
Docker, generates a token, runs `ghcr.io/gsoultan/hermod-ml` (`--deep-learning`
for the `-dl` image, `--version` for a release) with `--restart
unless-stopped` on port 8090, waits for it to answer, and prints the address
and token to paste. `deploy/compose/compose.yaml` runs Hermod and the worker
together with one token from a `.env` file.

Nothing disappears any more when the worker is missing: **Train a model**, the
Datasets panel, **Train again** and **Retrain automatically** stay on the page,
disabled, with the reason beside them. In the Algorithm lists, PyTorch MLP and
Keras MLP — now labelled "Keras MLP — TensorFlow (neural network)" — stay
listed on a slim worker, disabled, saying they need the deep-learning worker
image. The Train dialog's Dataset, Task and Algorithm fields gained one-line
help. See [docs/ml.md](docs/ml.md#in-the-console) and
[Connect the worker](docs/ml.md#connect-the-worker).

The page is also tidier. It has one main button, **Add model**, which first
asks how: **Train a new model from my data** (the Train dialog, off with the
reason while the worker is missing) or **Connect a model that's already
running somewhere**. Connecting is now two short steps — **Where it runs**,
then **What it takes** — with plain labels (Name in Hermod, Kind of server,
Server address, Model name on the server, Inputs), one line of help under
every field, examples as placeholders, the access token secret, timeout and
single input tensor folded under **Advanced options**, and mistakes (no
`http://`, a slash in a name, a token pasted where a secret name goes)
reported under the field with how to fix them before anything is sent. The
fields and the saved model are unchanged. The models list shows a plain status
(**Version N live**, **Not live yet**, **Connected**) and puts each model's
other actions in one **…** menu with descriptive names — **Try it with one
row**, **Versions and going live**, **Serving key for apps**, **Monitoring**,
**Where it is scored**, **Train again**, **Retrain automatically**, **Edit
connection**, **Delete model** — instead of a row of icons. An empty list says
what a model is in one sentence and points at **Add model**. Datasets, jobs,
scripts and quotas moved from panels stacked under the list to the **Data**,
**Training jobs**, **Scripts** and **Limits** tabs, each with one line saying
what it holds.

## [1.18.0] — 2026-10-12

AI automation and machine learning. Workflows can call LLM providers, retrieve
from vector stores and run agents whose writes wait for approval, with budgets
and a kill switch per vhost. Models can be trained in Hermod by the `hermod-ml`
worker, served from workflows, REST, gRPC and MCP, and watched for drift. Also
new: a chat trigger, structure, parsing and reference-data nodes, feature
engineering nodes and 42 more expression functions.

Also in this release: Oracle CDC with LogMiner, MySQL and MariaDB members in
transactional sink groups (XA), Kafka exactly-once delivery, data lineage and
impact, recommendation models and scenarios for sales teams, asynchronous ML
jobs, guided training for people new to machine learning, a prompt before
leaving the workflow editor with unsaved changes, and a README split into pages
under `docs/`.

### Upgrading

Nothing is required: every AI and ML feature waits until it is configured.
Three behaviour changes come with AI automation, described in full under
[Added — AI automation](#added--ai-automation):

- Self-correction no longer changes a running workflow. A retry increase is a
  proposal to approve, and Safe Mode is recommended rather than entered.
- Mapping suggestions are off unless `HERMOD_SELF_HEALING_AI_PROVIDER` is set.
- The AI Enrichment and AI Mapper nodes leave the palette. Saved workflows that
  use them keep working.

One behaviour change comes with the move to franz-go:

**The Kafka sink spreads keyed records by key.** The connectors moved from
`segmentio/kafka-go` to `franz-go`. The sink used to pick the partition with the
fewest bytes queued; it now hashes the record key (the message ID), so records
with the same ID land on the same partition in order, and records without one
are spread across partitions in batches. A topic whose consumers relied on an even
spread of records with few distinct IDs will see it change. The source now reads
`read_committed`, which changes nothing on a topic nobody writes
transactionally, and SASL credentials on the source are actually sent: they
were set up on a transport the reader never used.

### Added — Recommendation scenarios for sales teams

A recommendation model can now be trained for one of five **scenarios** from
sales lines plus optional customer, product, visit and salesman tables:
**visits** (which customers a salesman should visit, as a day-by-day plan
within their visits per day and working days, each day ordered by distance
when customers have coordinates), **products** (what to offer a customer),
**reorder** (when each customer is due to order each product), **audience**
(who to offer a product to) and **similar** (products like a product).
Training holds the last period back and reports scenario metrics next to
named rules of thumb (`most_overdue`, `biggest`, `popular`); on a generated
B2B history the visit plan's `ordered_in_period@k` was 0.44 against 0.32 to
0.41 for them. `POST .../ml/recommend-check` reports data problems
(few customers, short history, unmatched ids, ...) as green, amber or red
with a fix before anything is trained. Existing recommendation models keep
working and answer as the products scenario.

`POST .../ml/models/{name}/recommend` (and the same body on
`/api/ml/serve/{vhost}/{name}/recommend` with a serving key) answers
`{"for": {"salesman" | "customer" | "customers" | "product"}, "period", "k",
"rules"}` with ranked items, each with reasons in plain words ("Usually orders
every 30 days; last order 41 days ago"), and a `recommendation_id`, which
every recommendation answer now carries. Business rules (filter, exclude,
boost, diversity, capacity, pin, block) are kept with the version and may be
tightened, never loosened, per call; a loosening rule is a 400. Up to 1000
customers per call. Scenario recommendations can be answered asynchronously
as a job, with a callback when it ends, like predict.

Feedback (`shown`, `accepted`, `dismissed`, `visited`, `ordered`) is posted
per `recommendation_id` and summarised per model, with an acceptance-rate
gauge. Datasets can refresh themselves from a database query on a cron
schedule, and a model can build its answers for every salesman, customer or
product into a table on a schedule (or from the new **Build recommendations**
workflow node); both are claimed so each run happens once across servers.
gRPC gains `InferenceService/RecommendScenario`, `recommendation_id` on
`Recommend` and a job's `recommend_scenario_result`; the MCP `recommend_<model>` tool and the Predict node's Recommend
mode take scenario calls. See "Recommendation scenarios" in docs/ml.md and the
plain-language docs/ml-recommendations-data-guide.md.

### Added — Recommendation scenarios in the console

The guided **Train a model** dialog asks what to recommend with five cards
(customers to visit or call, products to offer a customer, when will they buy
again, who will want this product, similar products), each with a real
example, and a **How to prepare your data** guide. **What data you need** lists
the tables each card needs, required and optional, with example rows and a CSV
template made in the browser; each table points at a dataset or an upload, and
its columns are guessed from their names and types for the person to confirm.
**Data health** shows the server's checks in green, amber or red with their
fixes and stops at red. **Rules** turns sentences into the contract's rules
(own customers, recently visited or bought, credit hold, active products,
promotions, margin, per-category limits, visits per day and working days), and
visit planning adds the five weights as sliders with a reset. The result is a
sentence against the simple lists ("62% ordered — the 'most overdue first' list
got 48%"), good, fair or weak, with the data summary, samples and, for visits,
a salesman's plan by day. **Try it** asks in the scenario's terms and posts
useful / not useful feedback; the result copies the sync and async calls and
saves a weekly build into a table. Monitoring shows the acceptance rate,
**Datasets** gets a refresh schedule with its last run and error, **Predict**
asks scenario models for a salesman, customer or product, and the palette gets
**Build Recommendations** (`ml_recommend_build`). A server without the
scenario routes keeps the one-table recommender.

### Added — the workflow editor asks before discarding unsaved changes

Leaving the editor after editing a workflow used to discard the edits silently.
Navigating away now asks Save, Discard or Cancel, and closing or reloading the
tab shows the browser's leave-page prompt. An edit that is undone does not
count as a change. Saving from the prompt continues to where you were going,
and a failed save keeps you in the editor.

### Added — Asynchronous ML jobs

Predict, recommend and train calls can run as **jobs**: send
`"respond": "async"` (or `Prefer: respond-async`) and Hermod answers
`202 {"job_id", "status", "status_url"}` at once, runs the call in the
background and keeps the answer for 7 days. A job shows its status, progress
in words ("2,000 of 5,000 rows") and, when it fails, why. A prediction job
takes up to 50,000 rows and paces itself within the vhost's
`max_predictions_per_second` quota instead of being refused by it. Jobs are
read and cancelled under `/api/vhosts/{vhost}/ml/jobs` (listed by any role on
the vhost, filtered by `model` and `status`; read and cancelled by an Editor)
and, for a job sent with a serving key, under `/api/ml/serve/{vhost}/jobs/{id}`
with that model's key only. A `callback_url` is posted the finished job,
signed with HMAC-SHA256 under the vhost secret `ML_CALLBACK_SECRET`
(`X-Hermod-Signature-256: sha256=…` over the timestamp and the body), retried
with backoff for up to eight tries, and refused for loopback, private and
link-local addresses. Over gRPC, `InferenceService` gains `SubmitJob`,
`GetJob`, `CancelJob` and the streaming `WatchJob` (additive to
`hermod.ml.v1`).

Every replica runs jobs (`HERMOD_ML_JOB_WORKERS`, default 2), claiming each for
a minute at a time, so a job whose replica restarts or dies is picked up again
by another; a vhost may have `HERMOD_ML_MAX_QUEUED_JOBS` jobs waiting (default
1000). Jobs live in the new `ml_jobs` and `ml_job_results` tables (SQL) or
collections (MongoDB), and go with their vhost. The **Train a model** dialog
now trains as a job, with a progress bar and a Stop button, and can be closed
while it runs; the Models page lists the vhost's **Jobs**; and a trained
version offers **Copy async call** beside **Copy API call**. New metrics:
`hermod_ml_jobs_submitted_total`, `hermod_ml_jobs_finished_total`,
`hermod_ml_job_duration_seconds` and `hermod_ml_job_callbacks_total`. See
[Asynchronous jobs](docs/ml.md#asynchronous-jobs).

**Behaviour change:** a predict or recommend call sent sync over REST or gRPC
is now given 10 seconds, or the model's own `timeout_ms` when that is longer,
and answers **408** (`DEADLINE_EXCEEDED` over gRPC) with a hint to send it
async. Set `HERMOD_ML_SYNC_TIMEOUT` (`30s`, or seconds) to change it, or `0`
for no limit as before. Workflow nodes and sync training are not affected.

### Added — Recommendation models

The ML worker trains a new kind of model, **recommendation**, from who-had-what
rows such as order lines: name the person, item and optionally strength
(quantity, rating) and time columns, and it learns with implicit ALS or item
similarity (`auto` tries both and keeps the better). Each person's latest picks
(a random share without a time column) are held back, and the result is reported as hit rate, precision, recall and
NDCG at 10 and catalog coverage, next to what recommending the most popular
items would score; the Models page says it in words ("For 34 of 100 people, one
of their top 10 was something they really picked next").

In the guided **Train a model** dialog it is the second answer to "What do you
want to do?": it asks which column is the person and which the item, and
optionally how much they liked it and when; skips the pre-flight check and the
quality cards (Auto always tries both methods; the method sits under
Advanced); and reads the result as good, fair or weak against recommending the
most popular items, with sample recommendations, Try it, Make it live and the
API call for a person's top 10. Training a recommender again opens on that
path, filled in. A `preset`, and a pre-flight check, are refused for a
recommendation model with a 400 that says why.

A recommendation model is called on the existing predict and serve routes with
`{"user", "k", "exclude_seen"}` for a person's top items or `{"item", "k"}` for
similar items, and answers `{"items": [{"item", "score", "reason"}]}`; an
unknown person or item gets the most popular items with reason `popular`. It is
served in-process from a small versioned file Hermod checks before use, logged
and held to the prediction quota like any model. gRPC gains
`InferenceService/Recommend`, the Predict node a Recommend mode, and MCP a
`recommend_<model>` tool. Monitoring shows coverage and the popular-fallback
share instead of drift. See "Recommendations" in docs/ml.md.

An older Hermod drops the model's task when it saves the model, so do not roll
back past this release with recommendation models in use.

### Changed — the README is split into docs/ pages

The README was 2,431 lines. It is now an overview (what Hermod is, the feature list,
install and the development quick start) with a list of topic pages, and everything
else moved without rewording to 14 pages under `docs/`: connectors, usage, workflows,
reliability, distributed transactions, PostgreSQL CDC, API sources, schema registry,
security, encryption, observability, deployment, performance and development. Links
into the old README sections now point at the page each section moved to.

`docs/connectors.md` gains a reference of every source and sink `type` the factory
builds, generated from the factory's own switches; a test fails when the two disagree.
The second, older feature list ("Enterprise Features") is removed: it repeated the
first, and its line on transactional interfaces still said only PostgreSQL implements
them with no cross-sink coordinator. Its one item missing from the first list, adaptive
throughput control, moved into it.

### Added — Smart Auto, training presets, two more algorithms and a pre-flight check

`algorithm: "auto"` no longer always trains a random forest: it cross-validates
several candidates on the training rows only (never the held-out rows) and
keeps the best. A new `preset` (`quick`, `balanced` by default, or `best`) sets
how many candidates, folds and settings it tries, within a time budget; any
other algorithm with a preset is a 400. `extra_trees` and
`hist_gradient_boosting` are new built-in algorithms; both export to ONNX tree
ensembles that in-process scoring serves. A lopsided classification target is
trained with balanced class weights and Auto judges classifiers by balanced
accuracy, now also among a classifier's metrics. Every version records a
`baseline` (the metrics of always guessing the most common class or the mean),
permutation `importance` (top 20, normalised) and data `warnings`; an Auto
version also its `preset` and a `leaderboard` of what it tried. `POST
/api/vhosts/{vhost}/ml/train-check` takes a training's body, trains nothing,
and returns the task, the target in words, usable rows, a role per column
(ID-like, constant, mostly empty, suspected leak) and warnings. The Train Model
node takes `preset`. The worker now also checks that an exported classifier's
probabilities, not only its labels, match the trained model's. See "Training"
in `docs/ml.md`.

### Added — guided training for people new to machine learning

**Train a model** on the Models page is now five steps instead of one long
form: pick a dataset and see its first rows; pick the column to predict, which
the new pre-flight check describes in words ("a yes/no question") and screens
for ID-like, constant, mostly empty and answer-leaking columns, leaving them
out with a one-click way to put them back; choose **Quick**, **Balanced**
(recommended) or **Best quality**; train; and read the result in plain words
("Right 87 of 100 times on rows it never saw", or "Typically off by 12.4"),
rated good, fair or weak against a model that only guesses, with what mattered
most, what Auto tried, and buttons to try it, put it live, or copy the API
call. Task, algorithm, device and network settings sit under **Advanced**, and
the raw metrics under **Details**. The Train Model node gets the same quality
picker, and an empty Models page walks through dataset, train and try. Extra
trees and histogram gradient boosting are offered as algorithms. Against a
server without the check or the new result fields, the dialog trains as before.
See [docs/ml.md](docs/ml.md#guided-training).

### Added — data lineage and impact

The **Data Lineage** page now shows how data flows through a vhost: the tables,
topics, files, endpoints and ML models its workflows read and write, joined into
one graph. Pick an asset to see every workflow and asset downstream of it,
nearest first, with the path to each — what breaks if it changes. The schema-change
analysis lists the same downstream assets, and both are limited to the vhosts
you have access to (so is the dashboard's lineage list, which previously showed
every vhost). See [Data lineage](docs/lineage.md).

### Added — MySQL and MariaDB in transactional sink groups

A transactional sink group can now include MySQL and MariaDB sinks alongside
PostgreSQL, so one batch commits to every member or to none of them, across a
crash. MySQL members use XA transactions and need MySQL 5.7.7 or later (8.0.30 or
later if binary logging is on) or MariaDB 10.5.2 or later, and an account that
can run `XA RECOVER` (`XA_RECOVER_ADMIN` on MySQL 8.0+); a group with a member
that does not meet these refuses to start. Hermod's XA transactions appear in
`XA RECOVER` with format ID `1213026116`. See
[MySQL and MariaDB members (XA)](docs/transactional-sink-groups.md#mysql-and-mariadb-members-xa)
before enabling.

### Added — Kafka exactly-once

A Kafka sink with a **Transactional ID** writes each batch as one Kafka
transaction. When the batch came from a Kafka source, the source consumer
group's offsets are committed in the same transaction, fenced by the group's
member ID and generation, so Kafka to Kafka is exactly-once: a pipeline killed
before its commit re-reads from the last committed transaction, and a producer
left behind is fenced and its open transaction aborted. A batch from a member
the group has since rebalanced away from is refused. `transactional_id` used to
be rejected; it is now a field on the Kafka sink form. The sink still does not
join transactional sink groups, because Kafka cannot commit a transaction a
previous process prepared.

### Forms, lists and live panels in the web UI behave as they say

- A database sink lists its tables again. Editing another field while the
  tables were loading cancelled the request and they never came back; the
  table picker was also never handed the list at all.
- Settings no longer warns about unsaved changes when nothing was changed, and
  now does warn after an edit to the S3 file-storage fields.
- The workflow list clears its checkbox selection when you change page, search,
  workspace or vhost, so a batch delete only reaches rows you can see.
- The vhost picker in the header lists the vhosts of your sources and sinks
  when you are not allowed to list vhosts, instead of offering only "All".
- A failed action shows one error, not two.
- The workflow page's live status and logs, and the header counts, reconnect
  after the server restarts or the network drops.
- The debugger keeps its latest 500 events; live status keeps the workflows
  that reported most recently; the dashboard chart starts empty when you
  switch vhost.
- Lookup editors opened from the node settings window list sources, not sinks.
- The live log panel stays on its newest line, which is at the top. Its header
  and clickable rows, and the Live Stream Inspector's node filter, work from
  the keyboard and tell a screen reader whether they are open or selected.
- The Live Stream Inspector says when a filter is hiding messages, rather than
  that none have arrived.
- The workflow page's graph draws validator, approval, log, collect,
  deduplicate and note nodes properly instead of as blank boxes.

### Fixed — a faster workflow editor that keeps each workflow's own state

The workflow editor no longer redraws itself on every live status update, log
line or step of a node drag, and a connection on the canvas only redraws when
its own numbers change, so large workflows stay responsive while they run.
Opening another workflow no longer shows the previous one's live logs, status,
samples or selected node. A Test that finishes after a newer run, such as a
field refresh, no longer puts the older results back. A node's Live Preview
clears when there is no longer a sample to run it on. Save, Test and Dry Run
shortcuts now use Cmd on macOS (Cmd+S, Cmd+Enter, Cmd+Shift+Enter), so Cmd+S
saves the workflow instead of opening the browser's Save dialog; Ctrl still
works everywhere.

### Added — Oracle CDC with LogMiner

The Oracle source has a **Change capture method**. **LogMiner** reads inserts,
updates and deletes from the redo logs, with before and after images, emitted
when each transaction commits and in commit order. A restart resumes from the
last acknowledged position and still delivers a transaction that was open when
Hermod stopped. It works connected to a PDB, to `CDB$ROOT` with the PDB named,
or to a non-CDB database, and can load the tables' current rows first. Test
Connection names any missing supplemental logging. Setup, grants and limits are
in [docs/oracle-cdc.md](docs/oracle-cdc.md).

**Incremental polling** stays the default, so existing Oracle sources are
unchanged. The source form now shows its ID field and poll interval while CDC is
on, which it used to hide.

The setup notes no longer say Oracle CDC uses LogMiner unless that method is
chosen, and no longer promise DB2 CDC: this build has no DB2 driver, so a DB2
source cannot connect. The unused Oracle and DB2 stubs in
`pkg/comm/source/cdc` are removed.

### Removed — the Terraform provider

`pkg/terraform/provider` declared `hermod_workflow` and `hermod_workspace`
resources and a `hermod_workspace` data source, but it never worked: every
create, read, update and delete, and the data source, returned "not
implemented". No release built a provider binary either — the stray `main`
under `ui/cmd/terraform-provider-hermod` was in no build or release target — so
there was nothing to install. Nothing that worked is lost. The Terraform plugin
SDK and the dependencies only it pulled in leave `go.mod`. Manage workflows and
workspaces through the API, `hermodctl` or the UI.

### Added — custom training scripts and GPU worker pools

An Administrator can save Python training scripts per vhost
(`train(df, spec)` and `export_onnx(model, spec)`) on a new **Scripts** tab of
the Models page, and an Editor trains with one as the algorithm
`custom:<name>`. Scripts are versioned by SHA-256, audited when saved or
deleted, and stored in SQL or MongoDB. The exported ONNX is checked against the
training's features and labels and test-run before it is kept. This is **off by
default** (`HERMOD_ML_CUSTOM_SCRIPTS`) and runs only on a worker pool of its own
(`HERMOD_ML_CUSTOM_WORKER_URL`; Helm: `mlWorker.customPool`), in a sandboxed
process with CPU, memory, file, process and time limits, on a pod with no
network egress. A training can also ask for `"device": "gpu"`, which runs it on
a GPU pool (`HERMOD_ML_GPU_WORKER_URL`; Helm: `mlWorker.gpuPool`); serving
stays on the main worker. See [docs/ml.md](docs/ml.md#custom-training-scripts),
including what the sandbox does not protect against.

### Added — models as MCP tools, and ML quotas per vhost

A model can be offered to MCP clients: turn on **Expose to MCP** on the Models
page and it is the `predict_<model>` tool on Hermod's MCP server, for callers
who may use its vhost, its arguments the model's features. An `ai_agent` node
calls a model with the new `ml_predict` tool kind. Each vhost can now be held
to ML quotas — datasets, rows and bytes per dataset, models, concurrent
trainings and predictions per second — set by an Administrator per vhost or as
server defaults with `HERMOD_ML_MAX_*`. Nothing is limited unless a quota is
set. A refusal is a 429 or 403 over REST and `RESOURCE_EXHAUSTED` over gRPC,
and is counted in `hermod_ml_quota_refusals_total`. See
[docs/ml.md](docs/ml.md#quotas).

### Added — watch models in use: prediction log and drift

A model can log what it is asked and answers: a share of its predictions, with
the fields you name masked, kept in the log store for as long as you set
(7 days by default) and listed under **Monitoring** on the Models page. It is
off until you turn it on, and never slows or fails a prediction. A model
trained in Hermod also reports drift: each version keeps statistics of its
training data, and Hermod compares live inputs against them every few minutes
as a population stability index per feature
(`hermod_ml_feature_drift{vhost,model,feature}`), with a warn and an alert
threshold per model and a notification when a feature passes the alert one.
See [docs/ml.md](docs/ml.md#monitoring).

### Added — neural networks with PyTorch and Keras

Two more training algorithms, `pytorch_mlp` and `keras_mlp`: a multilayer
perceptron for classification and regression, on the same inputs as the other
algorithms and exported to the same ONNX contract, so a model can be retrained
with a network without changing what calls it. Layer sizes, epochs, batch size,
learning rate and early-stopping patience can be set under **Advanced** in the
Train dialog and on the Train Model node. They need the new
`hermod-ml:<version>-dl` image (CPU-only PyTorch and TensorFlow, linux/amd64;
Helm: `mlWorker.image.variant=dl`); the default image stays slim, and Hermod
offers only the algorithms the running worker can train. See
[docs/ml.md](docs/ml.md#image-variants).

### Added — chat trigger

A **Chat** source receives one message of a conversation and answers with the
workflow's reply, so a chatbot is a chat source followed by an AI Prompt node
with memory. Messages come from a web page (`POST /api/chat/{path}` with
`{conversation_id, message, user, metadata}`, or the embeddable widget served at
`/api/chat/widget.js`), from a Slack app (Events API, signature checked, answer
posted in the thread) or from a Telegram bot (webhook secret checked, answer
returned in the webhook response). A server authenticates with the source's API
key; the widget uses a public widget key that is accepted only from the
source's allowed origins. A chat source with no credential answers nobody.
Credentials may be `secret:NAME` references. New template: AI Chat Assistant.
See [docs/ai-automation.md](docs/ai-automation.md#chat-trigger).

### Added — 42 more expression functions

Expressions could not pad an id, pull a number out of text, move a date by a
week or read a key inside a JSON column without a Script node. Every Set
Fields, Formulas, condition and template expression now also has:

- **Null and default:** `default`, `nullif`, `is_null`, `is_empty`.
- **Text:** `len`, `starts_with`, `ends_with`, `pad_left`, `pad_right`,
  `regex_extract`, `regex_replace`, `title`, `slug`, `normalize_space`.
- **Numbers:** `floor`, `ceil`, `mod`, `pow`, `min`, `max`, `clamp`, and
  `format_number` with en, de, fr, id, it and nl separators.
- **Dates:** `date_add` (`7d`, `-1w`, `1h30m`), `date_diff`, `date_trunc`,
  `to_timezone`, `parse_date`, `weekday`, `epoch_ms`.
- **JSON and lists:** `json_get` (`address.city`, `phones[0]`), `json_parse`,
  `json_stringify`, `array_len`, `array_join`, `array_contains`, `first`,
  `last`. Each also reads a list held as JSON text.
- **Encoding:** `base64_encode`, `base64_decode`, `url_encode`, `url_decode`,
  and `hmac_sha256(text, secret_name)`, which signs with a vhost or server
  secret named by the expression and never with a key written into it.

A call that cannot be answered — a bad pattern, an unknown time zone or unit, a
pad width over 10000 — is null, as it is for the existing functions. A
regular expression is at most 1024 bytes. The function picker and the help
list them under two new categories, JSON & lists and Encoding. See
[docs/expression-functions.md](docs/expression-functions.md).

Text that looks like a call to one of these names is now evaluated as one: a
Set Fields value of `Title (draft)` was null and is now `Draft`. Quote a value
meant as text.

### Added — train models in Hermod

Hermod trains models now, through **hermod-ml**, a worker that runs beside it
(`HERMOD_ML_WORKER_URL`, `HERMOD_ML_WORKER_TOKEN`; Helm: `mlWorker.enabled`).
On the **Models** page a vhost keeps datasets, uploaded as CSV or Excel or read
with a query from one of its database sources, and trains a model on one with
scikit-learn or XGBoost. Each training is a new version, scored on rows held
back; it goes live always, never, or when it reaches a minimum score, and any
version can be put live later. The **Train Model** node does the same from a
workflow. A trained model is called like any other: the Predict node, REST and
gRPC. See [docs/ml.md](docs/ml.md).

### Added — structure, parsing and reference-data nodes

Eight nodes for reshaping and enriching records without a script. Under
**Structure & Parsing**: **Flatten** and **Unflatten** (nested objects to
`a_b_c` keys and back, with a separator, a depth limit and a choice for
arrays), **Explode** (one record per array element, the other fields kept, at
most `maxItems`), **Parse Field** (JSON, CSV, XML or key=value text into
structure; XML document types are refused, so entities never expand),
**Template** (Go text/template over the record into a field, with a strict mode
and an output cap) and **Field Diff (CDC)** (only the columns a change event
changed, with old and new values). Under **Advanced Transformations**:
**Reference Lookup** (a CSV, TSV or Excel file held in memory and re-read when
it changes, merged by key; it reads only from the upload directory and the
directories listed in the new `HERMOD_REFERENCE_DIRS`, with `../` and symlinks
resolved before the check) and **Geo** (haversine
distance in km, mi or m, and point in a GeoJSON polygon; no geocoding). See
[docs/structural-nodes.md](docs/structural-nodes.md).

### Added — collect datasets and retrain models

The **Collect Dataset** sink appends each record a workflow sends it to a
dataset of the workflow's vhost on hermod-ml, mapped and masked as configured,
in batches, up to a row cap. A model trained in Hermod can now **retrain
automatically**: on a cron schedule, once its dataset has grown by a number of
rows, or both, with the go-live rule deciding whether the new version serves.
Each retraining runs once across Hermod servers and never beside another
training of the same model; the Models page shows how the last one went. See
[docs/ml.md](docs/ml.md).

### Added — score trained models in-process

A model trained in Hermod can now be scored inside Hermod instead of on the ML
worker: set **Scoring** to in-process on the Models page, or
`PUT /api/vhosts/{vhost}/ml/models/{name}/scoring` with
`{"scoring":"in_process"}`. Hermod reads the live version's ONNX graph from the
worker and evaluates it in pure Go — linear, random forest, gradient boosting
and XGBoost models, matching onnxruntime to within 1e-5. On one machine a
one-row prediction took 6–12 µs in-process against 1.7–2.4 ms on the worker
over loopback, and 100 rows 82–685 µs against 2.5–4.6 ms. A graph with an
operator the scorer does not support, or rows it cannot score exactly, goes to
the worker as before; the status says why, and
`hermod_ml_in_process_scoring_total` counts both paths. The default stays the
worker. The worker gains `GET /v1/models/{vhost}/{name}/versions/{version}/model.onnx`,
so upgrade it with Hermod. See [docs/ml.md](docs/ml.md#in-process-scoring).

### Added — AI automation

Workflows can call Claude, ChatGPT, Gemini, DeepSeek, Mistral, Groq, OpenRouter,
Together, xAI, Ollama or any OpenAI-compatible endpoint, with keys read from
vhost secrets. New nodes: AI Prompt (with conversation memory for chat
webhooks), AI Extract, AI Embed, AI Classify, AI Retrieve (pgvector, Pinecone)
and AI Agent, whose writes wait for human approval by default and which can call
tools on remote MCP servers. Also new: run history with replay, run a workflow
with a payload, a retry policy on any node, AI call metrics, three AI templates,
an MCP server at `/api/mcp` for workflows tagged `mcp`, a workflow builder that
drafts from a description, and self-healing proposals that apply only when
approved. See [docs/ai-automation.md](docs/ai-automation.md).

**Behaviour changes.** Self-correction no longer changes a running workflow: a
retry increase is now a proposal to approve, and Safe Mode is recommended, not
entered. Mapping suggestions are off unless `HERMOD_SELF_HEALING_AI_PROVIDER` is
set, and they mask personal data. An approval can be decided once (a second
decision answers 409), and approvals are listed, read and decided only within
the caller's vhosts. Exported workflows have plaintext AI keys replaced with
`[REDACTED]`. The AI Enrichment and AI Mapper nodes leave the palette; saved
workflows that use them keep working.

### Added — AI budgets and a kill switch per vhost

A vhost can limit what its AI nodes and agents spend each month, in tokens and
in cost worked out from prices it sets, for the whole vhost and for single
workflows, on the new **AI Budget** page. At 80% of a limit Hermod logs it,
counts it in `hermod_ai_budget_warnings_total` and sends a notification. At
100% calls are refused before they reach the provider, with an `AI budget:`
error that sends the record down the node's error branch. Refusals are counted
in `hermod_ai_budget_blocked_total`. A kill switch stops every AI call in the
vhost at once. Usage is kept in storage (SQL or MongoDB), shared by every
replica and counted per UTC calendar month. A call is checked before it is made
and counted after, so a month can end slightly over a limit. When the budget
cannot be read, calls are refused. Changes are audited. The legacy AI Enrichment
and AI Mapper nodes are not covered. See
[docs/ai-automation.md](docs/ai-automation.md#budgets-and-the-kill-switch).

### Added — call machine-learning models from workflows, REST and gRPC

A vhost can register models that a model server runs — any server speaking the
Open Inference Protocol (KServe, Triton, Seldon MLServer, BentoML) or MLflow's
scoring API — on the new **Models** page. The **Predict** node (Machine
Learning) sends a record's fields to a model and writes the answer onto the
record. With a serving key, other applications call the same model at
`POST /api/ml/serve/{vhost}/{name}` or `hermod.ml.v1.InferenceService/Predict`.
See [docs/ml.md](docs/ml.md). Training models in Hermod follows in a later
release.

### Added — feature engineering nodes

A new *Feature Engineering* palette group prepares records for a model:

- **Scale** — min-max or z-score with statistics fitted at training time, typed
  per field or pasted as a JSON blob. They are never refitted on live records,
  so a model is served the scale it was trained on.
- **Encode** — one-hot over a fixed category list with an "other" bucket,
  label encoding from a category-to-integer mapping, or a stable FNV-1a hash
  bucket.
- **Bucketize** — a number into bins by explicit edges, with labels and a
  choice for values outside the edges.
- **Rolling Features** — count, sum, mean, std, min and max per key over the
  last N records or a time window.
- **Anomaly Score** — a per-key z-score or IQR score against the key's recent
  values, with an is-anomaly flag above a threshold.

Rolling Features and Anomaly Score hold at most 10 000 keys per node by
default, dropping the least recently seen. Their windows are in memory unless
**Keep windows across restarts** is on, which saves them to the state store as
Aggregate's persistent mode does. See
[docs/ml.md](docs/ml.md#feature-engineering-nodes).

## [1.17.0] — 2026-10-06

A vhost keeps its own secrets, and the secret manager reads only its prefix. A
webhook, gRPC or WebSocket source can answer with what the workflow did, and the
gRPC source takes a stream of records. Set Fields offers the functions it has
always run, and a function in a node's field needs a target field. A webhook
source's API key is now checked.

### Upgrading

**Secrets are read from the secret manager, and the env manager reads only its
prefix.** `secret("X")` and `env("X")` in an expression, and `secret:X` in a
connector's config, read `HERMOD_SECRET_X` — or the prefix set under
Settings → Security — and never the bare variable `X`. Rename every variable a
workflow reads this way, for example `PANMAIL_API_KEY` to
`HERMOD_SECRET_PANMAIL_API_KEY`. Until you have, start Hermod with
`HERMOD_SECRETS_ALLOW_UNPREFIXED=true`: bare names are read again and the log
names the first one read that way. That switch will be removed. A blank prefix
under Settings → Security now means `HERMOD_SECRET_`; it used to mean every
variable.

**A Mapping, Data Conversion, Aggregate, Fuzzy Lookup or Term Extraction node
whose field is a function call needs a target field.** With
`lower(source.status)` as its field and no target, such a node used to write
its result to a field named after the expression — in the message as
`{"lower(source": {"status)": …}}` — and stay green. It now fails that record
with "set a target field", and a workflow holding such a node is refused when
it is saved or started. Open the node and set its Target Field. A node whose
field is a plain path is unchanged.

**A Fuzzy Lookup or Term Extraction node built in the editor starts doing what
its form says.** A Fuzzy Lookup's options were never read, so it changed
nothing; it now writes its match to `<field>_fuzzy` and its score to
`<field>_score` on every record — or fails the record if its Options are not a
JSON list. A Term Extraction's Min Word Length and Stopwords were never read
either, so its terms may change. Check what follows such a node — a sink's
columns, a condition on the result — before upgrading a workflow that has one.

**A webhook source's API key is now checked.** If a webhook source has an API
key saved — the form has always offered one — its endpoint now answers 401 to a
request that does not carry it in the `X-API-Key` header. It used to accept
every request. Before upgrading, make sure each sender of a keyed webhook sends
the header, or clear the key on the source.

### Added — a vhost keeps its own secrets

There was nowhere in Hermod to save a secret. `secret("NAME")` read the
server's environment or an external manager, the same for every vhost, so a new
API key meant changing the server's configuration. The new **Secrets** page
saves secrets per vhost:

- A value is encrypted with the crypto master key, and is never returned by the
  API or shown again; the page lists names, who changed them and when. Rotating
  means typing the new value.
- Administrators manage any vhost's secrets; Editors manage those of the vhosts
  they have. Viewers see nothing, the names included.
- A workflow reads its own vhost's secrets first and the global secret manager
  after, so existing `HERMOD_SECRET_*` variables and Vault entries keep working
  and a vhost can override a shared name. It never reads another vhost's.
- A rotation or a deletion is seen by the next message, without a restart.
- In the workflow editor, **Insert variable** also lists the vhost's secret
  names.

A preview shows what an expression produced, so Test, Live Preview and Run
Simulation run as a vhost only for someone who has it. Anyone who can write a
workflow that uses a secret can still see its value in that workflow's preview;
the page's write-only rule protects the stored value, not a value in use.

Not covered yet: Test Connection on a source or sink resolves `secret:NAME`
from the global manager only, while the running workflow also reads the
vhost's; and the Pebble storage backend, which has no vhosts, has no vhost
secrets. Deleting a vhost deletes its secrets.

### Added — Set Fields offers the functions it has always run

A Set Fields value has always been an expression — `lower(source.email)`,
`now()`, `coalesce(source.nickname, source.name)` — but the editor never said
so there. The only list of functions sat beside the Formulas node, held 13 of
the engine's 33, and clicking one added a new row instead of writing into the
value at hand. So functions were typed from memory, and a wrong guess is not an
error: `time.now()` is written out as that text, and a misspelt name writes
null.

- **Insert function**, the ƒ button inside a Set Fields or Formulas value,
  lists every function by what it is for — Text, Number, Date & time, Convert,
  Logic, IDs & secrets — with what it does, an example, and the value the
  engine answers for that example. Search finds one by name or by what it does:
  "default" finds `coalesce`, "time.now" finds `now()`.
- Picking one applies it to the value the row holds — `source.name` becomes
  `upper(source.name)` — or to the text selected in it. In an empty value it
  writes the call with its first argument selected, so the variable picked next
  becomes that argument. In a value that is text with `{{ }}` tokens it is
  written as a token.
- A value written like a call that the engine will not run says so under the
  row, with the function probably meant: "time.now is not a function, so this
  is written as the text you see. Did you mean now()?"
- The function library is beside the rows of a Set Fields node too, and it and
  the help now list all 33 functions rather than 13 and 27.
- A condition offers the same picker: on its Field, where `status` becomes
  `lower(source.status)`, and on its Value, where a call is a `{{ }}` token.
- So do the fields of Mapping, Data Conversion, Aggregate, Fuzzy Lookup, Term
  Extraction and Rate Limit. Applying a function to a field keeps the node
  writing where it wrote: `status` becomes `lower(source.status)` and the
  target field becomes `status`.

The Mask node's field said "Field or expression" and suggested
`lower(source.email)`. It is read as a path, so that named no field and the
node passed every record through unmasked. It says "Path of the field" now.

### A function in a node's field no longer writes to a field named after it

Mapping, Data Conversion, Aggregate, Fuzzy Lookup and Term Extraction take "a
field or an expression" and, with no target field set, write the result to a
name built from that field: Mapping back to the field, Fuzzy Lookup to
`<field>_fuzzy`. For `lower(source.status)` that name was the expression's own
text. A message splits a name at its dots, so the mapped value landed under
`{"lower(source": {"status)": "Paid in full"}}`, where no sink has a column
for it, and nothing reported it.

- Such a node now needs a target field, and says so: in the editor beside the
  field, when the workflow is saved or started, and on the record if it gets
  that far. See **Upgrading**.
- `source.status` as a field is the field `status`, and is written back to
  `status`. It used to be written to a new `status` under `source`.
- Mapping and Fuzzy Lookup have a **Target Field** input. Both nodes have
  always read one, but the editor had nowhere to set it, so a function in
  either could not be made to work from the editor. A Fuzzy Lookup's score
  goes beside its match (`city_match_score`) when the field is a call.
- Term Extraction's Target Field showed "keywords" for a node that had none
  set, while the node wrote to `<field>_terms`. It shows what is set, and
  names the default.

### Fuzzy Lookup and Term Extraction read the settings their forms write

Two nodes ignored what their own editor saved, and stayed green.

- **Fuzzy Lookup matched nothing when built in the editor.** The Options box
  stores JSON text, `["Jakarta", "Bandung"]`, and the node read only a list,
  as an API client sends one. With text it had no options and passed every
  record through unchanged. It reads both now. Options that are there but are
  not a list — `Jakarta, Bandung` — fail the record with the shape they should
  have, and the editor says so under the box; they used to count as none.
- **Term Extraction's Min Word Length and Stopwords did nothing.** The form
  wrote `minLength` and `stopWords`; the node read `minLen` and a list built
  into it. It reads the form's keys now, and still reads `minLen`. Stop words
  are added to the built-in ones, in any letter case.
- The Options box shows a list from an API-made node as JSON instead of as
  `Jakarta,Bandung`, and Stopwords no longer shows one blank word when none
  are set.

See **Upgrading**: a saved node of either kind changes what it writes.

### The Execute SQL form and the SQL builder are laid out for writing a statement

The Execute SQL node's form opened with a banner describing a lookup, then one
card that held the database, the returned-rows settings and the missing-variable
setting, then the query builder squeezed into a third of the drawer: at 1600px
wide the editor was about 250px and the schema list 130px.

- The form is four numbered steps in the order they are decided: **Database**,
  **Statement**, **Returned data**, **Missing values**. The node's column of the
  drawer is wider.
- The builder is one workspace: an editor with line numbers that does not wrap
  the statement, and **Variables**, **Schema** and **Templates** tabs beside it
  or below it, by the room it has rather than by the window's width. The expand
  button opens the same workspace large, with the schema and the results next to
  the editor; before, it opened the editor alone.
- **Schema** reads the tables when it is opened and marks key and generated
  columns. **Templates** writes the statement for the open table — insert, insert
  and return the row, update, insert-or-update, delete — in the database's own
  dialect, with a variable per column. It leaves a generated column and a column
  with a default out of an insert unless the message has a value for it. Using a
  template replaces the statement and offers to put the old one back.
- In an Execute SQL node the builder knows the statement writes: it starts empty
  instead of showing a `SELECT` that was never saved, offers the keywords a write
  uses, and labels what **Run statement** returns as returned rows.
- **Format** no longer rewrites text inside a string literal or a `{{ }}`
  variable. `'salt and pepper'` was reformatted with a line break in it, which is
  what was then written to the database. It also lays out `INSERT`, `UPDATE`,
  `DELETE`, `ON CONFLICT` and `RETURNING`.
- A failure to read the schema is shown in the Schema tab; it was shown as
  "Query failed".

**Live Preview no longer runs an Execute SQL node while it is edited.** A
preview runs the node, so the statement was executed against the database at
every pause in typing: a finished `INSERT` wrote a row each time and an
unfinished one raised two error toasts. The node now previews when **Run
Preview** is pressed, and the form says so. Every other node previews as before.

The db_lookup and batch SQL builders get the same workspace and keep their
`SELECT` keywords, default query and **Run Query** button.

### A lookup's Cache TTL applies as soon as it is changed

Changing **Cache TTL** on a DB Lookup or API Lookup node did nothing to results
already cached. Setting it to `0` stopped new results being stored and went on
returning the stored one — for up to an hour on a DB Lookup, five minutes on an
API Lookup — so a query such as `select current_timestamp` kept returning the
same value from **Test** and from a running workflow. A shorter TTL was ignored
the same way. A node whose TTL is `0` now never reads the cache, and a changed
TTL starts from a fresh result.

### Escape in Insert variable closes the list, not the node's settings

**Insert variable** and **Insert function** open a list over a node's settings.
Pressing Escape to dismiss the list closed the settings as well: with the list
just opened, from its search box, or after a click on its text. The function
list had been fixed for the first two of those and not the third.

Escape now closes the list only, wherever the focus is in it, and the variable
list takes the focus when it opens. A second Escape closes the settings, as
before.

A field in the variable list can be picked from the keyboard: Tab to it and
press Enter. The fields were rows that only a click reached, so the list could
be opened without a mouse and nothing in it chosen; the secrets listed under
them already were buttons.

### Run Preview says when it has nothing to run on

A node behind a queue has no sample until someone asks for one: the editor
never reads a queue on its own. With no sample, **Run Preview** returned without
doing or saying anything and the panel stayed on "No preview yet"; the reason was
in another column of the drawer. The preview panel now says there is no sample
and has a **Fetch a sample** button, and Run Preview is disabled until there is
one. The preview runs by itself once the sample arrives.

### Execute SQL keeps the rows its statement returns

An Execute SQL node ran every statement in a way that has nowhere to put a
result, so `INSERT ... RETURNING id` wrote the row and dropped the id. The
message left the node as it arrived, and Run Preview — which shows that message
— showed nothing new.

The node has a **Returned Rows Field**. Name one and the statement's rows are
written into the message under it: `RETURNING` on PostgreSQL, SQLite and
MariaDB, `OUTPUT` on SQL Server. **Rows to keep** chooses the first row as an
object, so a generated key reads as `inserted.id`, or every row as a list. The
shape follows that choice and never the number of rows that came back; a
statement that returns none writes null, or an empty list, over whatever was
under that name. A list holds at most 1,000 rows, and the statement is still
read to its end.

It is opt-in: a node that names no field behaves as before, so a statement that
already had a `RETURNING` clause does not add a field to messages a sink is
mapping. The editor says so when a statement returns rows that nothing keeps.

With returned rows kept, **Affected Rows Field** is the number of rows returned.
A statement with no result set has no count to read on that path, and the field
is left out rather than written as 0. In node config the keys are `resultField`
and `resultRows` (`first` or `all`).

### A workflow can no longer read the server's environment

`env('X')` was `os.Getenv`, and `secret('X')` and a connector's `secret:X` fell
back to it, so anyone who could edit a workflow could read any variable of the
Hermod process. `env('HERMOD_JWT_SECRET')` in a Set Fields value returned the
JWT signing key through the editor's Test button, and a condition value could
test it for equality. `{{env.X}}` was the only spelling refused. Every spelling
now reads the secret manager, which reads only its prefix.

`secret()` in an expression now also reads the manager you configured — Vault,
OpenBao, AWS or Azure — where it only ever read environment variables. An
expression reads its secrets once per message, so answers are kept for a minute
(at most 256 names), concurrent lookups of one name share a call, and a lookup
gives up after two seconds rather than holding messages behind a manager that
does not answer.

### The trace exporter no longer logs its endpoint URL

OpenTelemetry's OTLP trace exporters logged their configuration at info level,
endpoint URL included (GO-2026-6505), and a collector URL can carry a token.
`otlptrace`, `otlptracegrpc` and `otlptracehttp` move to v1.45.0, where that is
fixed; the OpenTelemetry core packages move to v1.45.0 with them.

### The Firebase (FCM) sink form says what a row becomes before a run does

The form laid out forty-five fields in one scroll and its defaults did not fit
together: the data setting sent the whole row, the oversize setting failed the
message, and FCM accepts 4096 bytes. A row wider than that failed at run time
with an error naming `on_oversize`, a key the form never showed.

The form is now in the order the decisions are made — the project, who receives
the message, what they see, what the app is handed — with the Android, APNs,
Web push and delivery options folded under it. A folded section says how many
of its settings are in use and opens by itself when a saved sink has any. The
data choices are described by what the app receives, extra values are entered
as rows rather than typed as JSON, and any templated field can take a column
from the upstream sample.

A **Preview** builds the message for the row the editor has, or one you paste,
and shows it with its data weighed against the limit and the largest entries
named. It is built by the sink's own code, sends nothing and needs no
credentials. `POST /api/sinks/fcm/preview` is the endpoint behind it.

A sink created from now on starts with **Selected fields**, written
into its config, so it cannot exceed the limit until something is added. A saved
sink that never named the setting keeps sending the whole row, as it always has.

The oversize error now names the largest entry and its size, and the two places
in the form that change the outcome.

A topic or a condition could not be chosen in the form: the picker read the
destination back out of the fields, found them all empty and returned to Device
token. It keeps the choice now, and a sink switched from a subscribe action
back to sending no longer keeps a second destination in a field that is not
shown.

The SMTP sink's **Preview template** answered every request from the sink form
with `cannot unmarshal bool`, because the form's settings include a boolean and
the endpoint read them as text. Both previews read the form's settings as the
save path does.

### A refusal that cannot succeed is not retried

A sink can say a message will be refused on every attempt — FCM does for a
payload over its size limit and for a device token that no longer exists. The
engine could not see that, so it retried anyway: the sink's own retry wrapper
three times, then the workflow's retry loop with its backoff, and the error read
"sink write failed after 3 retries: fcm: permanent failure". For a dead FCM
token every one of those attempts was another call to FCM.

Such a refusal now goes to the dead-letter sink on the first attempt. Without a
dead-letter sink it is reported at once and the message is left unacknowledged
as before, after the same wait the retries would have taken, so a source that
redelivers it does not spin. The circuit breaker no longer counts these
refusals: a run of stale device tokens used to open it and stop delivery to
every live device behind them. A sink marks such an error by wrapping
`hermod.ErrPermanent`.

### Added — a webhook, gRPC or WebSocket source can answer with what the workflow did

A webhook or gRPC source answered its caller as soon as the record was queued —
`dispatched` — and there was no way to learn whether the workflow delivered it.

Each has a **Response** setting now. **Asynchronous** is what it always did.
**Synchronous** holds the caller until the workflow has finished with the record
and answers with a `status` (`delivered`, `completed`, `dead_lettered`, `failed`),
the `error` when it failed, and the `record` as the workflow left it. A
**Response timeout** bounds the wait — 30s unless set, 5m at most — and when it
runs out the caller is told `pending`: the record is still being processed and
must not be sent again. The webhook endpoint answers 200, 502 or 202 to match;
`Publish` gains `error` and `record` on its response and succeeds for every
status. See *Synchronous responses* in the README.

The WebSocket source, which dials a server and reads frames, has the same
setting. Synchronous writes a result frame back on the connection for each frame
read — the frame's `id`, the `status`, the `error` and the `record` — where it
used to write nothing.

The inbound WebSocket endpoint, `/api/ws/in/<path>`, feeds the webhook source
with that path, so it follows that source's setting: Synchronous answers each
frame with its result where an asynchronous source acknowledges it.

A source that does not set it behaves exactly as before, and a message nobody is
waiting for costs the engine one metadata lookup.

A failed write parked in the dead-letter sink now carries its reason as
`_hermod_last_error`. The parked row named the sink and the time and not why.

### Added — the gRPC source takes a stream of records

A producer with many records opened one `Publish` call for each. `PublishStream`
is the same exchange over one long-lived, bidirectional stream, with the same
request and response messages: every record sent is answered with one response
under that record's `id` — `dispatched`, or for a source that responds
synchronously, what the workflow did with it. Answers are matched by `id`; for a
synchronous source they can arrive out of order.

A record that cannot be queued is answered `rejected` and the stream stays open.
A record the source's API key does not cover ends the stream with the error.
When the producer closes its side, the stream ends once everything already sent
has been answered. The key is checked when a path is first used on a stream and
again every 30 seconds, so a key that is changed or removed stops working on
open streams within that long.

Existing `Publish` clients are unaffected. Clients generated from the previous
`source.proto` keep working; regenerate to get `PublishStream`.

### Test Connection no longer cuts off a source that is receiving

Pressing **Test Connection** on a gRPC, webhook, GraphQL or form source whose
workflow was running stopped the source receiving. The workflow went on
reporting itself as running; every request for its path was refused — `no gRPC
source registered for path`, or a 404 from the webhook endpoint — until the
workflow was restarted.

These sources have nothing to connect to. Each holds a path, and what arrives
for the path is handed to it. The test builds a second source from the same
configuration, pings it and closes it, and building one took the path: the
newest registration owned it, so that a workflow moving between engines is
received by the one taking over. The probe was the newest, and when it closed it
owned the path and removed it. Sampling a source and the worker's health check
build a source the same way.

A source built while another holds its path now waits, and takes the path over
when it starts reading or when the holder closes. A probe is never read, so it
takes nothing. A source built while the path is free still receives at once.

Three of the four registries released their lock before sending, so a request
arriving as a source closed could send on a closed channel. All four now share
one registry that holds the lock across the send.

### A record a filter drops is no longer treated as a failed delivery

A filter that drops a record routes it nowhere, and the engine could not tell
that from a record no sink could be resolved for. Since the second was found
acknowledging records during a sink outage, the engine has refused to treat
either as handled. So every record a filter dropped on purpose was **parked in
the dead-letter sink** — or, with none configured, **never acknowledged to its
source** — and counted and logged as undeliverable.

The workflow now says why a record went no further. A record is *filtered* when
a filter, validator or deduplicate node let it go no further, or its outcome had
no edge to follow — and nothing else happened to it: no node failed, no sink
node went unresolved, nothing is holding it. A filtered record is acknowledged
and parked nowhere. Anything the workflow cannot account for is still refused,
exactly as before; one unexplained branch outweighs any number of deliberate
drops.

A synchronous caller is told `filtered` (200 from the webhook endpoint), where
it was told `failed` or `dead_lettered`.

If a dead-letter sink has been collecting the records a filter dropped, it stops
receiving them. Nothing needs doing; the records already there were never
failures.

**A producer could have its own records acknowledged undelivered.** The engine
reads three markers on a message to decide that a record it routed nowhere was
nonetheless handled, and a producer can put any metadata on its record. A record
that arrived carrying `_hermod_delivered_inline` or `_hermod_dead_lettered` was
acknowledged and dropped whenever its workflow routed it nowhere. All three
markers are now removed from a record as it enters the workflow.

### The FCM sink sends change events, and its data section says what data is

**Templates failed on every change event.** The workflow editor offers a CDC
row's columns as `after.<column>` and `before.<column>`, and the sink rendered
its templates over the data map alone, which has neither key. A token, title or
any other field inserted that way failed every message with `map has no entry
for key "after"`. Templates now see `after` and `before` — the change event's
two images — and `meta` beside `metadata`.

**A delete could not be addressed.** A delete carries its row only as a
before-image, so `{{.fcm_token}}` found nothing and the message failed — on the
very event the form names as the reason to unsubscribe a device. A delete's row
is now its before-image, for templates and for **All fields** data alike.

Addressing a message by `{{.after.fcm_token}}` now keeps `fcm_token` out of
its data, as `{{.fcm_token}}` always did. A registration token is a capability;
it is not sent to the device it addresses.

The preview built its message by adding every key of the sample as a column, so
a captured change event previewed with `after` and `before` as two data keys a
run never sends. It builds the message the way a run receives it.

The **App data** section opens by saying what data is — hidden key–value pairs
for the app's code, never shown to people — and asks one question: which fields
the app gets. The choices are **Selected fields**, **All fields** and **Whole
row as JSON**; with Selected fields, ticking a column of the incoming row adds
it under its own name. The column a message is addressed by is not offered.

The **Preview** no longer waits for a button. It follows the form as it is
edited and shows the notification as a phone draws it, who receives it, the
data as a table, and whether the row would be sent. A form with no recipient
yet asks for one instead of reporting a failure.

The service account key can be uploaded as the file Firebase downloads, and a
key that is not JSON, or is JSON without a `private_key`, is said beside the
field instead of at save or on the first message.

### The gRPC source checks its API key on a fresh install, and says how to call it

**A fresh install checked no API key until it was restarted.** The gRPC ingress
took its copy of the storage when the listener started. On a first run that is
before any database exists, and first-time setup handed the new database to
everything except the ingress. With no store to read keys from it skipped the
check, so a gRPC source with an API key accepted calls carrying no key, or the
wrong one, until the process was restarted. The ingress now asks for the current
store on every call. The same stale copy meant that after a database switch the
ingress went on reading keys from the previous database; it reads the current
one now.

A path the current database holds no gRPC source for is refused with `no gRPC
source is configured for path`. It used to mean "no key required", which left a
keyed path open whenever the database and the running workflows disagreed. A
source saved with an empty path is keyed under `/grpc/default`, where it
listens; its key used to be skipped.

If you set up Hermod and have not restarted it since, restart it or upgrade:
until then the gRPC port accepts unauthenticated publishes to keyed sources.

**A record sent as `after` arrived empty.** `PublishRequest` has `after` and
`payload`, and the message has one body. The handler stored `after` and then
stored `payload` over it, so a producer that sent only `after` got `dispatched`
back and the sink received an id, an operation and a table with no row. The row
is now taken from `payload`, or from `after` when `payload` is empty.

**The source form says how to call it.** It used to say "Logical gRPC path for
the source" and show `/api/grpc/my-source` as its example — a placeholder copied
from the webhook form, where the path is a URL. Here it is a label the client
sends in `PublishRequest.path`. The form now says that, and below the fields:
that Hermod serves one fixed service so there is no `.proto` to upload, which
port to call, that the source only receives while its workflow runs, that the
reply does not wait for the sinks, a `buf curl` command built from the path
typed, and the contract to copy. The setup instructions for a gRPC source show
the same guide; they used to ask for a source type. `source.proto` documents
every field, and the README has a full section.

### A webhook source's API key is checked, and its signing secret can be set

**The API key did nothing.** The webhook source form has an "API Key (Optional)"
field and said requests must include it as `X-API-Key`. The key was saved and the
endpoint never read it: an operator who generated one had an endpoint that took
any request, and a form saying otherwise. The endpoint now refuses a request
without the key with 401. See *Upgrading*.

**The credential the endpoint did check could not be set in the form.** That is
the signing secret: an HMAC-SHA256 of the request body, sent as
`X-Hub-Signature-256` or `X-Webhook-Signature`. The form has a **Signing secret**
field now. A source with both a key and a secret asks for both.

**An unreadable store opened the endpoint.** The credentials are in the source's
stored configuration. When the store could not be read, the webhook and GraphQL
endpoints treated the request as one for a source with no credentials and
accepted it. They answer 503 now.

The form source no longer shows an API key field. Its endpoint answers browsers
and has never checked one.

## [1.16.2] — 2026-09-29

The Set Fields editor has room to work in. A **Focus editor** button gives a
node's configuration the full width of the panel, and long expressions and JSON
values wrap or grow instead of being cut off.

### Upgrading

Nothing to do. The change is in the editor only; saved workflows are unchanged.

### The Set Fields editor has room to work in

The transformation panel split the screen three ways, so a Set Fields mapping
got about a third of it between the source data and the live preview. The
**Focus editor** button beside the node's help icon now gives the configuration
the full width and brings the side panels back when pressed again; the choice
is remembered. Set Fields and Advanced nodes also get a wider middle column by
default. In each row, an expression wraps onto more lines instead of being cut
off, and a JSON value starts taller and has **Format** and a larger editor. The
Fields (JSON) view starts at twenty lines.

## [1.16.1] — 2026-09-28

A Set Fields value written as a JSON object reads the `source.` paths and
`{{ }}` tokens inside it, where it used to send the path text itself. The Set
Fields and Advanced panels edit a mapping as rows or as JSON, with room for
long paths and object values.

### Upgrading

**A Set Fields or Advanced value can change what it writes.** Text inside an
object or array value that starts with `source.` or holds a `{{ }}` token is
now read instead of written as it stands, and a `{{ }}` token in any value now
resolves. A mapping that meant that text literally writes the value it names
instead. Every other value is written as before.

Hermod now pins panmail-sdk to its `v0.1.0-rc.3` tag instead of the untagged
commit 1.16.0 used. The Go code is the same, so nothing changes.

### A Set Fields value that is a JSON object reads its `source.` paths

`column.after.QueryParams` set to
`{"session": "source.after.session.sessions.0.access_token"}` wrote the object
through exactly as configured, so the path text went out where the token
belonged, and a request built from it sent that text as the session. Only a
value that was a single string was ever evaluated. Inside an object or an array,
text that starts with `source.` or holds a `{{ }}` token is now read; every other
value is kept as written, so `"007"` stays `"007"` rather than becoming the
number 7 the way a row's own expression would.

`{{ }}` tokens resolve in every Set Fields and Advanced value:
`{{source.after.token}}`, `{{.after.token}}`, and text such as
`Bearer {{source.after.token}}`. The panel said to use `{{.field}}`, but no value
resolved it. A token that is the whole value keeps its type, so an object stays
an object. `{{env.X}}` reads nothing, as in every other template, and a value
read from the message is never read again as a token or an expression.

The node also stopped handing its configured object to the message. A later
node writing into that object — `column.after.QueryParams.page` — wrote into
this node's config, so every following message carried the previous message's
value, and two messages in flight wrote the same map.

### The Set Fields panel edits a mapping as rows or as JSON, with room for both

The raw-JSON box was two lines tall — `minRows` does nothing on a textarea that
is not autosized — and each row cut its path and value to about a dozen
characters, showing an object value as `[object Object]` and replacing it with
that text on the next keystroke. The panel now shows one editor at a time,
switched with **Visual | JSON**:

- A row gives its target path and its value the full width, and wraps its
  controls below the path in a narrow drawer. A value is an **Expression** or
  **JSON**; switching keeps it.
- The JSON view grows with its content, offers **Format**, and opens in a larger
  editor.
- A stored `0` or `false` shows as itself instead of an empty box.
- The syntax guide says what the engine reads. The "Quick add from source"
  badges, which listed the first five fields, are gone: **+** beside a field in
  Available Fields does the same for any field.

The Advanced node uses the same panel.

## [1.16.0] — 2026-09-28

A workflow can list a panmail tenant's email providers. The new **Panmail
Providers** node writes each provider's `id`, `name`, `type` and
`allowedDomains` into the message, so the provider id a panmail sink sends with
no longer has to be copied off the Email Providers page.

A node that writes a field the way the editor names it — `after.<column>` — no
longer wipes the rest of the row for every node after it. An `api_lookup` behind
such a node sent its body with every `{{.after.x}}` empty, so Refresh and Run
Simulation were refused while Test API Call passed. A refused `api_lookup` now
names the tokens it sent empty, and its form is rebuilt for editing a request.

Branches that meet again deliver every message, and a condition can compare a
row with its own before-image. A running workflow whose condition sent one
branch through a node and the other straight to the same sink could lose every
message on the straight branch, depending on the order its edges were drawn. A
`{{.before.status}}` or `{{.after.status}}` in a condition's value rendered as
empty text, so `=` was false for every row. An If node that gives every message
the same answer — no conditions, a condition with no field, or an operator
Hermod does not know — is now refused when its workflow is saved or started.

A join fires when one of its branches filters the message out or fails. Such a
branch was never counted as done, so the join never fired and the message the
other branch brought was never written. Opening an If or Filter saved through
the API no longer takes the editor down.

### Upgrading

**A write to `after.<column>` on a CDC message lands in the row.** It used to
create a nested `after` object holding only the written field, and that object
became the message's after-image: what a sink received as the row, and what
every later `{{.after.x}}` read. The row now keeps all its columns, with the
written one changed. Nothing is known to depend on the nested object. On a
message without an operation, and on a row with a real column named `after`,
the write nests as before.

On a version without this fix, name the field without the prefix
(`scheduled_at`, not `after.scheduled_at`) in the node that writes it.

The `api_lookup` form stores headers, query params and the body exactly as it
did, so saved workflows need no change.

**An If node that cannot decide is refused on save and start.** A condition node
with no conditions sent every message down TRUE; one with a condition that has
no field, or an operator such as `==` or `equals`, gave every message the same
answer. None of it was reported. Saving or starting such a workflow from the
editor now fails, naming the node and what to fix. A workflow that already runs
one keeps running, including when Hermod restarts, until it is saved or started
again.

The messages a rejoining branch lost were never acknowledged as delivered: with
a dead-letter sink they are parked there, and without one they stayed on the
source and were logged as "Messages delivered nowhere".

A condition, filter, switch case or router rule whose value holds a `{{ }}`
token for anything but one of the row's own columns — `{{.after.x}}`,
`{{.before.x}}`, `{{.operation}}`, `{{.table}}`, `{{.meta.x}}` — now compares
against that value instead of empty text, so its answer can change.

**A join fires when one of its branches filters the message out or fails.** A
workflow with such a join now writes the message its other branches brought,
where it used to write nothing. A join none of whose branches delivered anything
still writes nothing, and a failed node's message still goes to the dead-letter
sink.

**The panmail sink words two refusals differently**, because panmail-sdk moved
to a newer commit for the Panmail Providers node. A refusal the gateway sends
without a message says "the gateway refused the request" where it said "the
gateway refused the send", and a send to a suppressed recipient now says "a
recipient is suppressed, so the whole message was refused". The sink treats
both as the gateway refusing the message, as before.

### Writing to `after.<column>` wiped the rest of the row

A CDC message's data map is its after-image, and every reader resolves
`after.x` to the column `x`. The write side walked the same path as a nested
key instead, so a `data_conversion` on `after.scheduled_at` or a `set` on
`column.after.channel` left an `after` object with one field in it — and from
then on that object was the row. The next node's `{{.after.user_id}}` rendered
as `""`. The operator's session API decodes that field as a UUID, so it refused
the body as `invalid request body`.

Test API Call did not see it. With no run to read from, it tested on the
source sample and skipped the node that broke the row. Refresh and Run
Simulation run every node, as a running workflow does. That workflow would have
been refused the same way on every message.

### A refused `api_lookup` names the tokens it sent empty

A refusal used to report only what the endpoint said. The endpoint could only
describe the body it received, and `invalid request body` does not say which
field was empty. The error now ends with the tokens that had no value:

```
api lookup returned status 400: {"code":"invalid_argument","message":"invalid request body"};
these tokens had no value and were sent empty: {{.after.user_id}}, {{.after.entity_id}}
```

Only the tokens are named, never their values. The check runs after a refusal,
not before each request.

### The `api_lookup` form edits a request the way an HTTP client does

Headers, query params and the body shared one tab of small raw-JSON boxes in a
narrow column, and Test API Call sat on a different tab. Now:

- Method and URL share one line, and Test API Call stays under them on every tab.
- **Params** and **Headers** are name/value rows, with the JSON one click away.
  JSON the rows cannot show without changing the request opens as JSON, as
  written. Each tab shows how many entries it holds.
- The **Body** is a large monospace editor. **Insert field** puts a `{{ }}`
  token at the cursor, quoted only outside a string. **Format** re-indents
  without rounding a 64-bit id, and **Expand** opens a full-size editor.
- A body on a GET is shown with a warning, because it is still sent. It used to
  be hidden.
- The last test result stays on screen, error text in full. A refused request
  raises one toast, not two.
- The form's hint said to insert values with `{field}`, which no template
  resolves. It now says `{{.after.column}}`.

### The editor says when a node's input skipped the nodes before it

When no run has happened yet, a node's input is the nearest payload up the
graph, usually the source sample. Test and the Live Preview then work on data
the nodes in between never touched. The editor now says how many nodes were
skipped, and **Run it on the sample** runs them.

### Branches that meet again lost messages on one of them

The usual way to tag the rows that match and pass the rest through is to draw a
condition's true branch through a node and its false branch straight to the
same sink. The sink waits for both edges, and a running workflow resolves the
branch a message did not take by pruning it. When the pruned edge was the last
to arrive, the sink was pruned too, with the message from the other branch
already waiting in it. Which edge arrives last follows the order the edges were
drawn, so one workflow could lose every message on its false branch and none on
its true one. The same held for a switch or router whose routes meet again.

The editor's simulation walks the graph its own way and showed both branches
delivering, so a preview could not reveal it.

### A condition's value resolves `after.`, `before.`, the envelope and `meta.`

Clicking a field in a condition value's picker inserts a token such as
`{{.after.status}}`, and comparing a row with its before-image is written
`{{.before.status}}`. The field beside the value resolved through the message;
the value resolved only the row's own columns, so those tokens — and
`{{.operation}}`, `{{.table}}` and `{{.meta.x}}` — rendered as empty text, and
`=` was false for every row whatever it held. A token now reads a path exactly
the way the condition's field does, including the text a number, a timestamp or
a byte column is compared as.

### An If node that cannot decide is refused

An empty condition list is true to the evaluator, which is right for a Filter —
no rule keeps everything — and wrong for an If node, which then sends every
message down TRUE and never uses its FALSE branch. A condition with no field
compares an empty value, and an operator the evaluator does not know matches
nothing. Each of these used to save, run and stay silent. They are now errors
when the workflow is saved or started, alongside the existing check for a regex
that does not compile, and the If node's editor says what an empty list does:
every message takes the TRUE branch. The engine itself is unchanged, so nothing
already running changes its routing.

### Opening an If or Filter saved through the API no longer crashes the editor

A workflow created through the API can store a node's `conditions` as a JSON
string. The engine runs it, but opening an If or Filter node handed the string
to the conditions editor and took the whole editor down. The string is now read
as the list it holds, and a value that is not a list shows no conditions.

### A join fires when one of its branches filters the message out

A join waits for every branch into it. When a node on one branch emitted
nothing, such as a filter dropping the message, that branch was never counted
as done, so the join never fired and the message the other branch brought it
was never written. That branch now counts as done, and the join fires with
what arrived, as Run Simulation already showed. A join none of whose branches
delivered anything still writes nothing.

### A join fires when one of its branches fails

When a node on one branch into a join failed, that branch was never counted as
done either, so the join never fired and the message the other branch brought
it was never written. A failed branch now counts as done: the join fires with
what arrived, and the message the failed node was holding still goes to the
dead-letter sink as before.

### Added — a `panmail_providers` transformation lists a panmail tenant's providers

A new **Panmail Providers** node (Advanced Transformations) writes the email
providers of a [panmail](https://github.com/gsoultan/panmail) tenant into the
message — `id`, `name`, `type` and `allowedDomains` for each — using
panmail-sdk's `ListProviders`. It is how a workflow finds the provider id a
panmail sink sends with, without copying it off the Email Providers page.

It needs the gateway URL and an API key with the `providers:read` scope. Those
two resolve `{{env.X}}` and `{{secret("X")}}` but never row data, so a record
cannot choose where the key is sent. The name filter may use row data. The list
is cached for five minutes by default (`ttl`, `0` turns it off), keyed on a
digest that never holds the key in the clear. Connection settings the gateway
returns are not copied into the message.

panmail-sdk moves to the `main` commit that added `ListProviders`, as no tag
carries it yet.

## [1.15.2] — 2026-09-28

A freshly set-up install sends its alerts. After first-run setup, Hermod sent
none — not to the email, Telegram, Slack, Discord or webhook channels
configured in Settings, and not to its own notification log — until the
process restarted.

### Upgrading

Nothing to do. Upgrading restarts Hermod, which was already enough to bring
alerts back on an existing install; the fix is for new installs, which now
alert from the moment setup finishes.

### A fresh install sends alerts without a restart

After first-run setup, Hermod sent no alert anywhere — not to the email,
Telegram, Slack, Discord or webhook channels configured in Settings, and not to
its own notification log — until the process restarted. A first run starts the
engine before it has a database, and the alert channels were created only when
the database was there from the start; setup attaching it later did not create
them. They now exist from the start and work from the moment setup finishes.
An install that has restarted since its setup was never affected.

## [1.15.1] — 2026-09-28

A connector or alert channel that authenticates through its request URL —
Telegram, Facebook, Instagram and TikTok, and Slack or Discord webhooks — no
longer publishes its token when a request fails before an answer comes back.
The error used to quote the whole URL, and from there it reached the log table,
the workflow's status and the "Workflow Error" alert sent to every notification
channel.

### Upgrading

**Rotate any credential that may already have leaked.** The fix keeps new
errors clean, but it cannot reach errors already stored in the log table, shown
as a workflow status, or sent as alerts. If a Telegram, Facebook, Instagram,
TikTok, Slack or Discord connector — or a Telegram, Slack, Discord or webhook
alert channel — has failed a request since it was configured, revoke its token
or replace its webhook, as the entry below describes. Nothing needs
reconfiguring.

### A failed request no longer publishes a connector's token

Several connectors authenticate through the request URL: the Telegram sink puts
its bot token in the path, the Facebook and Instagram sinks and sources and the
TikTok source put an `access_token` in the query, and a Slack or Discord webhook
URL is the credential itself — as it is for the Telegram, Slack, Discord and
webhook alert channels. When such a request failed before an answer came back —
a DNS failure, a network outage, a token pasted with its trailing newline — the
error quoted that URL in full. The error then went to the log table, became the
workflow's status, and was sent in the "Workflow Error" alert to every
notification channel; a failed alert also reached Settings → Test. The URL in
those errors is now cut to its host, `Post "https://api.telegram.org/[redacted]":
dial tcp: ...`, which still says which service could not be reached. The
Facebook sink also carried the post's text in its URL, so row data no longer
reaches those errors either, and the TikTok source no longer sends its token in
the URL at all — the `Authorization` header it already sent is what TikTok
reads.

If any of those connectors or channels has failed a request since it was
configured, treat its credential as exposed and rotate it: revoke the bot token
with @BotFather, regenerate the Facebook or Instagram access token, and replace
the Slack or Discord webhook. The fix does not reach errors already stored.

## [1.15.0] — 2026-09-27

A formula can split text: `split(source.full_name, " ", 0)` is the first word
of a name, in one field where it used to take two nodes. This release also
fixes four ways a workflow wrote wrong data or none: text functions wrote a
number of a million or more in exponent form, `hash()` and `abs()` returned
null, a new Join / Enrich node passed every record through untouched, and a
preview could write into the state store that running workflows read. Both join
nodes now describe what they actually do.

### Upgrading

Nothing to configure, but four fixes change what an existing workflow can
write. Each replaces output that was wrong; check any workflow that came to
depend on it.

- **A Join / Enrich node whose mode was never changed now looks records up.**
  The editor showed Lookup, but the node passed every record through. It now
  adds `joined_` fields wherever a stored record matches. It needs a state
  store, under Settings → Platform → Global State Store; without one it fails
  and says so.
- **Text functions write a value the way the sample panel shows it.** `concat`,
  `tostring`, `lower`, `upper`, `trim`, `replace`, `substring`, `contains`,
  `eq` and `date_format` now write a number of a million or more as its digits
  rather than in exponent form, an object or a list as JSON, and a missing
  field as empty text rather than `<nil>`. So `eq(source.missing, "")` is now
  true, as the matching condition already was.
- **`hash()` and `abs()` return values** where they returned null.
- **Previews and workflow Tests no longer write to the state store.** They read
  it, so a lookup preview shows what running workflows have stored, but
  anything a preview stores or counts stays with the preview.

### Join / Enrich looks up by default, and a preview never touches live state

A new Join / Enrich node shows Lookup as its Join Mode but saved no mode until
someone changed it, and the engine read an empty mode as neither store nor
lookup: the node passed every record through, with no error. An empty mode is
now lookup, as shown, and a mode that is neither is an error.
**Upgrading:** a Join / Enrich node whose mode was never changed starts looking
records up, adding `joined_` fields wherever a stored record matches.

A node's preview and a workflow Test were handed the live state store, so
previewing a Join / Enrich in store mode wrote a record into the state running
workflows read — and aggregate, row_count and sampling nodes, which keep
counters in the same store, were handed it too. A preview now reads the live
store but keeps every write to itself: a lookup shows what running workflows
have stored, a store and a later lookup work within one preview, and nothing
it does reaches the live store. Without a configured state store Join / Enrich
cannot work, in a preview or a running workflow; it now says so, and where to
set one: Settings → Platform → Global State Store.

### `hash()` and `abs()` return a value

The Formulas function library offered `hash(s, [algo])` and the help listed
`abs(n)`, but the engine implemented neither, so both returned null — in the
preview and in every record.
`hash(value)` is now the lowercase hex SHA-256 of the value's text, and
`hash(value, "md5")` its MD5 — for matching a system that already stores one;
any other algorithm, or a missing value, gives null. A hash is a fingerprint,
not anonymisation: an unsalted hash of an email is reversed by hashing guesses.
`abs(n)` drops the sign, reading text that holds a number as that number and
anything else as 0, as `add` already does.

### Text functions write a number as its digits

`concat`, `tostring`, `lower`, `upper`, `trim`, `replace`, `substring`,
`contains`, `eq` and `date_format` rendered their inputs with Go's `%v`, which
writes any number of a million or more in exponent form: `concat("ORD-",
source.order_id)` gave `ORD-1.704207845e+09`, `substring(source.order_id, 0, 4)`
gave `1.70`, and `eq(source.order_id, "1704207845")` was false. They now write a
value the way the sample panel and conditions show it: a number as its digits,
an object or a list as JSON rather than `map[a:1]` or `[a b]`, and a missing
field as empty text rather than `<nil>`. So `eq(source.missing, "")` is now
true, as the matching condition already was, and a Set field that used to hold
`<nil>` is now empty.

### The two join nodes described something neither does

The header over both join editors said "Combines several fields into one. Pick
the fields and the separator." Neither node combines fields, and neither editor
has a list of fields or a separator to set. Stateful Join now says it holds
records until the expected number with the same key have arrived, then merges
them into one; Join / Enrich says it saves each record under a key, or copies a
saved record's fields onto records with the same key. Each first step names a
control its editor shows. To combine fields into one string, use `concat()` in
a Set node.

### A formula can split text

A Set or Formulas node can now split text: `split(source.full_name, " ")` is
the list of parts, `split(source.full_name, " ", 0)` is the first of them, and
`-1` is the last. Splitting a name into first and last name used to take two
nodes — a Data Conversion to Array, then a Set node to pick each part — and now
takes one field each. The text is cut exactly as Data Conversion cuts it: each
part trimmed, a comma when no separator is given, and a value that is already
a list used as it is. A number splits as the digits it is shown as. An index
past either end gives null rather than an error, so
`coalesce(split(source.full_name, " ", 2), "n/a")` supplies a default. The
function library and the help list it.

## [1.14.1] — 2026-09-27

The workflow panel's Transformations tab lists transformations only, instead of a
second copy of every source and sink below them.

### Upgrading

**Nothing to do.** The change is in the editor alone: no configuration, stored
workflow or engine behaviour is touched, and every source and sink is still in
its own tab.

### The palette's Transformations tab listed every source and sink too

The workflow panel's Transformations tab showed each source and sink category
again below the transformations: a second DATABASES section of sources, then
the sinks. The Sources and Sinks tabs each listed only their own. Searching for
a source from Transformations printed "Nothing here matches" directly above the
entries it had just counted as absent. The tab now lists transformations only,
as the other two tabs do, and a search for anything else points to the tab that
has it.

## [1.14.0] — 2026-09-26

A date conversion can write its date in a named time zone. A UTC timestamp
written as a date used to land on UTC's day, which for an operator in Jakarta
is a day early for seven hours of every day; a date row's Time zone now writes
it on the operator's own day, and reads a value that carries no zone as that
zone's local time rather than as UTC.

### Upgrading

Nothing to do. The time zone is set per date row, and a row without one
converts exactly as it did in 1.13.0.

### A date can be written in a named time zone

A Data Conversion row converting to Date wrote its date in whatever zone the
value carried, which is usually UTC. For an operator in Jakarta,
2026-09-18T20:00:00Z is already the 19th, so a date-only output format was a
day early there for seven hours of every day.

A date row now has a **Time zone**, searched from the zones the browser knows.
Dates are written in it, and a value with no zone of its own, such as MySQL
`DATETIME` text or `18/09/2026 20:00`, is read as that zone's local time rather
than as UTC. Without an output format the row still hands over a date/time
value: the same instant, now carrying the zone's offset. A value that a database
driver has already turned into a UTC time is converted as UTC, because by then
nothing says the column had no zone. Rows without a zone behave exactly as
before. A zone name that does not exist, or `Local` (whatever zone the server
runs in), fails the node instead of writing dates in the wrong zone.

## [1.13.0] — 2026-09-25

Routing is decided one way everywhere. A message that matched a router rule or
switch case with no name went down every route in the running engine, a message
resumed after a wait or approval skipped edges a live message takes, and the
editor's test run ignored a router's choice. A test run now draws the path it
took on the canvas. Refreshing Available Fields carries a new sample through
every node after it, and a workflow with two sources is previewed with each
source's own data. A date conversion writes its date in a format picked from a
list, the dead-letter edges are drawn, and an `api_lookup` with a JSON body is
sent as JSON.

### Upgrading

**Two routing fixes change where messages go.** A message that matches a router
rule or switch case whose name was cleared now takes only the edge from that
rule's own handle (`rule_1`, `case_1`), not every edge out of the node. A
message resumed after a wait or approval now also follows unlabelled edges, as
live traffic does, so at an approval an unlabelled edge carries both decisions;
label it to route only one. Edges drawn in the editor always carry a label, so
the second change reaches workflows created or imported through the API.

**An `api_lookup` with a JSON body sends a different request.** It now carries
`Content-Type: application/json` unless the node's headers set one, and a
quoted token that resolves to an object or array is sent as that value rather
than as text. An endpoint that accepted the old request may treat the new one
differently.

**A date row's old Date Format is now its Input format.** It only ever described
how a value is read, so upgrading changes no output. A row that set it
expecting the written date to change still writes a timestamp until an Output
format is chosen.

**An exported workflow no longer carries sampled rows.** `lastSample` and test
result payloads are left out of the bundle; the stored workflow keeps them, so
an imported copy arrives without them.

### A date conversion's format changed nothing

A Data Conversion row converting to Date had one "Date Format" field, and it
only told the node how to *read* the value. Setting it to "02 January 2006" to
get "18 September 2026" changed nothing: the layout did not match
2026-09-18T04:30:57.333046Z, so the node read the timestamp as ISO 8601 instead
and wrote it back out unchanged.

A date row now has two formats:

- **Output format** is how the date is written. "Keep as a date/time value", the
  default and what every existing row does, hands the sink a timestamp for a
  date or timestamp column. Any other choice writes text, such as
  "18 September 2026", in the value's own time zone.
- **Input format** is how the value is read. ISO 8601 needs none; pick one for
  values like 18/09/2026.

Both are chosen from a list that shows each format as the text it produces,
instead of being typed as a Go layout. A layout the list does not have is still
available as a custom layout. The editor flags the two mistakes Go accepts
without complaint and offers the corrected layout: a real year where Go's
reference year belongs ("02 January 2026" prints "18 September 18186"), and
letter codes like DD/MM/YYYY, which Go prints as they are. The engine refuses an
output format that prints no part of a date, whatever On Error says, rather than
write the same text into every row.

Stored rows convert exactly as before: `format` is still the layout a value is
read with. A row that set it expecting the output to change needs an Output
format chosen.

### The dead-letter edges are drawn, and Data Pulse flows the right way

A workflow with a dead-letter sink is meant to show where failed messages go.
Each sink should have a dashed orange edge to the dead-letter sink, and with
Prioritize DLQ on, a dashed blue recovery edge should lead back to the source.
Neither was ever drawn. Both start at a sink, a sink has no outgoing handle,
and the canvas draws no edge it cannot attach to one. They now attach to hidden
anchors that nothing can be dragged from or connected to, and they appear as
intended, labelled DLQ and RECOVERY. The failure edges drop from the bottom of a
sink into the top of the dead-letter sink. The recovery edge arcs from its side
back up into the source.

Data Pulse, the animation on every edge, ran backwards, from target to source.
It now runs from source to target, and each loop restarts without a visible
jump.

### A resumed message skipped edges without a label

A message coming back from a wait or approval node is routed by a different
path from live traffic, and that path kept its own copy of the routing rule.
Once a branch was named, it followed only the edges labelled for that branch.
The running engine also follows unlabelled ones. So after a resume, a condition,
switch or router could skip a node a live message reaches. An approval node
whose edges have no labels delivered nothing after either decision.

Resumed messages now follow the engine's rule. Edges drawn in the editor always
carry a label, so this changes workflows created or imported through the API.
One consequence at an approval: an unlabelled edge now carries both decisions,
because an unlabelled edge follows every branch everywhere else in the engine.
Give the edge a label to route only one decision.

### A router rule or switch case with no name sent messages down every route

A message that matched a router rule or switch case whose name had been cleared
went along every edge out of the node: to every other rule's branch and to
`default` as well. This happened in the running engine, not only in the
editor's preview.

The engine returned an empty branch for the unnamed rule, and an empty branch
means "every edge". The editor, meanwhile, draws that rule's handle as `rule_1`
(or `case_1` for a switch), and that is the label on the edge leaving it. The
engine now names an unnamed rule or case the same way, so the message takes
only the edge from its own handle. Rules and cases with names route exactly as
before.

### A simulated router sent the message down every route

The editor's Test run followed a node's chosen branch only for condition and
switch nodes. A router's choice was ignored, so the simulation sent the sample
along every route. Every node after the router showed output the engine would
never produce for that message.

The simulation now decides which edges a node's output takes by the same rule
the engine uses, a single function the two share rather than two copies. A node
that names a branch sends the message along the edges labelled for it and along
unlabelled ones. That also settles a rarer case: a switch case with no label
that matched sent the message only along unlabelled edges in the simulation,
and along every edge in the engine. Both now send it along every edge.

### A test run shows the path the message took

Running a simulation from the editor used to leave the canvas unchanged, even
though the notification said "Active paths are highlighted". The code that
highlighted them was removed in an earlier refactor and never replaced. Data
Pulse, which is on by default, already drew every edge as the same animated
blue dash, so nothing stood out.

The canvas now shows the run:

- **The path is drawn.** Edges the message travelled along are green and
  animated from source to target, with green arrowheads. Edges it did not take
  fade back. On a condition, switch or router, only the branch it chose lights up.
- **Every node says what happened there.** A green ring and ✓ mean the node
  passed the message on. Yellow means it was reached but emitted nothing, for
  example a filter that dropped it. Red means it failed; hover the badge for
  the error. Grey means nothing reached it, and the node is greyed out.
- **One summary on the canvas.** A bar at the top counts each outcome, lists the
  nodes that failed and why, and clears the run.

To know which edges the message took, the canvas needed the engine to say so.
`POST /api/workflows/test` now reports two more fields on each step:
`taken_edges`, the IDs of the edges that node's output travelled along, and
`skipped`, set on a node nothing reached. Before, an unreached node was
reported only as `filtered`, the same as a node that dropped the message. It
still reports `filtered`, so existing readers see no change.

### Refreshing Available Fields now reaches every node after it

One click on the refresh icon beside AVAILABLE FIELDS now updates that node's
fields and Live Preview, then the next node's fields and Live Preview, and so on
down the branch. The refresh stores a fresh sample and runs the whole workflow
on it. Each node reads what the node before it emitted in that run, and its Live
Preview re-runs because its input changed. Several things stopped the new
sample on the way:

- **The run was refused on a workflow with no sink yet.** That is every workflow
  while its nodes are being set up. The refresh now asks for a partial preview,
  which still rejects a broken graph (no source, a cycle, an edge to nowhere)
  but not an unfinished one. The Test button still refuses anything the engine
  could not start.
- **A saved copy outranked the new sample.** Test Connection writes the sample
  into the source node as `lastSample`, and saving the workflow keeps it, so it
  outlived the table it described. The sample stored on the source record now
  comes first, and `lastSample` is used only when nothing is stored.
- **Old test results pinned every node.** A refresh that captures a new sample
  now discards results that ran against the old one.
- **One failed node sent everything after it back to the source.** A node now
  reads the nearest output the run produced, so the nodes after a failure keep
  whatever the nodes before it added.

The refresh reports in one notification. It says where the new sample stopped:
a source that could not be sampled, or the node that failed on the new data.
Before, a run that was refused showed two red toasts, even though the refresh
itself had worked.

### A workflow with two sources was previewed with one source's data

The workflow test fed one message to every source node. So refreshing fields
on one branch, or pressing Test, showed that branch's columns on every other
branch. When the sample fetch failed, the run fell back to the first source in
the workflow, not the branch being refreshed. Each source node is now seeded
with its own sample. `POST /api/workflows/test` accepts `messages`, a sample
per source node id, and `partial`; a request that uses neither behaves exactly
as before.

### Run Simulation in the Configure Test modal ran nothing

The button called the test with no arguments, and the request builder read a
field from that missing argument, so it failed before any request was sent. It
now runs the modal's input message.

### A sink had no way to refresh the fields it maps

Every other node refreshes its fields beside the list it shows. The sink form
already took the refresh handler but never rendered a control for it. Inside
the workflow editor it now shows how many fields arrive from upstream, with the
same refresh control.

### An exported workflow carried rows sampled from its sources

The export already dropped a source record's stored sample. It did not drop the
same data held in node config: `lastSample` and a test result's payload, both
rows out of a real database. So the data went into the bundle, to wherever the
file was sent. Both keys are now left out of the export; the stored workflow
keeps them.

### An api_lookup with a JSON body was refused, and a jsonb field went out as broken text

The body went out with no `Content-Type`, so an endpoint that requires
`application/json` (most JSON APIs) refused the call, and the error said only
`api lookup returned status 415`. Each `{{ }}` was also pasted into the body as
raw text. A jsonb field in quotes, `"{{.after.profile}}"`, arrived as its JSON
text inside a string, which is not valid JSON, and any value holding a quote
broke the body the same way.

A JSON body is now resolved inside the JSON. A string that is one whole token
and resolves to an object or an array is sent as that object or array; every
other resolved value is written as an escaped JSON string, so a scalar in quotes
keeps the type it had. The layout, key order and number literals of the body
are kept exactly as written. The request carries `Content-Type:
application/json` unless the node's headers set one. A refusal's error now
includes up to 256 characters of what the endpoint replied. A body that is not
valid JSON before its tokens are filled in is resolved as text, as before.

## [1.12.0] — 2026-09-23

Templates read a message the same way everywhere. A `{{ }}` path naming the CDC
envelope, a virtual field or a column holding JSON text used to resolve in one
node and bind `NULL` in the next, and the editor's SQL builder disagreed with
the pipeline about the same query — a `db_lookup` that returned rows on screen
and enriched nothing when it ran. Workers now report how big their machines are
rather than only how busy. Two SQL Server failures are closed, one of them a
start-up that named neither the setting nor the value.

### Upgrading

**An unsupported metadata store now refuses to start, by name.** Hermod keeps
its catalogue in SQLite, PostgreSQL or MySQL. Anything else used to fall off the
end of a switch and reach `sql.Open` with an empty driver, failing with
`unknown driver "" (forgotten import?)` — a message naming neither the setting
that was wrong nor the value in it. `mssql` is the reachable case, because the
settings API accepted it while start-up did not. If an instance is configured
that way it started before and will now refuse, with a message saying what may
be used instead. That is the same configuration failing either way; only the
report changed.

**Templates that quietly resolved to nothing now resolve.** A path naming the
CDC envelope (`after.`, `before.`), a virtual field (`operation`, `table`,
`schema`), `meta.`, or a column holding JSON text bound `NULL` — or rendered as
`''` — in `db_lookup`, `execute_sql`, `api_lookup`, conditions, routers,
filters and sink mappings. Those now bind the value. This is the fix, but it is
a behaviour change: a lookup that appeared to do nothing may start enriching, a
`whereClause` that matched no row may start matching, and any workflow built
around the broken reading will produce different results. Worth a look at
anything whose templates use those paths before rolling out.

**A worker that has not been upgraded reports zero capacity.** Capacity is sent
at registration, so in a mixed-version fleet an older worker shows zero cores,
memory and disk until it restarts on the new build. Zero means "did not say",
not "has none" — the dashboard and the workers page render it as unknown rather
than as a full disk.

### An `api_lookup` sent its request with the field left empty

`api_lookup` resolved its URL, query parameters, headers and body against the
message's data map. That map *is* a CDC message's after-image, so a template
naming the envelope — `{{.after.id}}`, the spelling the editor offers — had
nothing to walk and rendered as the empty string. The request still went out,
with `''` where the id belonged, and what got reported was the endpoint's 4xx
rather than the value that never arrived. All four now resolve through the
message, so they answer the same paths every other template does.

### Conditions, mappings and `whereClause` now read a column the way a SQL template does

Fixing SQL templates left the fix stranded in one node. A column holding JSON
*text* rather than a decoded object — a `text`/`varchar` column holding JSON,
MariaDB's `JSON` (a `LONGTEXT` alias), a body that arrived as a string —
resolved for `{{.payload.id}}` inside a `db_lookup` query and stayed empty in
the condition, the router, the sink mapping and the email template beside it.
One Hermod, one column, two answers.

The descent now lives in `GetValByPath`, which is the single function
`GetMsgValByPath` consults first and every map-form template resolves through.
Conditions, routers, filters, `mask`/`encrypt`, `foreach`, `join` and every sink
mapping follow from that one change, and the copy that had been added to the SQL
resolver was removed rather than left as a second implementation. It sits below
both the fast walk and the gjson round trip those two are held equal by, so
neither changes.

`whereClause` in `db_lookup` was the other half left behind. It could not read
`after.`, the virtual fields or `meta.` while `queryTemplate` in the same node
could, and it was deliberately left alone the first time: `bindingDigest`
renders that same clause to build the cache key, so widening the clause without
the key lets two messages differing only in `after.x` share one cache entry —
the first row served to both, for the life of the engine. Both now read through
one `clauseResolver`, and `lookupCacheKey` no longer receives the data map at
all, so rendering the clause a second way there is not expressible rather than
merely discouraged.

The TypeScript side already parsed a JSON string mid-path, so this brought Go
level with its twin rather than the other way round; both sides are now pinned
by tests.

### A SQL template could not read the paths every other template accepts

A `{{ }}` token in a SQL template — `db_lookup` in query mode, `execute_sql`,
and the editor's SQL Query Builder — resolved by walking the message's data map
literally. Every other template in Hermod resolves through the evaluator, which
also answers the CDC envelope (`after.`, `before.`), the virtual fields
(`operation`, `table`, `schema`) and `meta.`. A CDC message's data map *is* its
after-image, so `{{.after.payload}}` had nothing to walk and was bound as NULL.

The builder disagreed, which is what made it hard to see. It resolved the same
text against the editor's sample, which is `ToMap()`-shaped and still carries
the envelope — so a query returned rows there and enriched nothing in the
pipeline. Nothing reported it: an unresolved token is deliberately bound as
NULL, a join on NULL matches no rows, and `db_lookup`'s default `onMiss` is
passthrough, so the target field was simply absent.

SQL templates now resolve through the message. `{{.after.payload}}`,
`{{.before.x}}`, `{{.operation}}` and `{{.meta.k}}` work in all three places,
and the builder agrees with the engine by construction: it builds the message
the engine would have built from the sample and resolves against that, sharing
one function with the preview endpoint rather than imitating it. A bare path
still keeps its Go type, so a bigint above 2^53 is unaffected — that remains
the spelling to use for a key.

Two things found on the way. `ToMap()` writes the envelope as raw JSON while
the function that reads a sample back understood only a decoded object, so an
in-process round trip dropped every row column silently; it happened to work
over HTTP, which decodes to an object first. And the builder merged a synthetic
`after.id` into every sample, so a row with its own `id` had two candidates and
Go's map iteration order picked one — the seed is now used only when there is
no sample at all.

A column holding JSON *text* rather than a decoded object was the last way the
two could disagree. pgx decodes a `jsonb` column to an object, and so does every
sample on its way through JSON to the editor — but a `text`/`varchar` column
holding JSON, MariaDB's `JSON` (an alias for `LONGTEXT` the driver reports as
`TEXT`), and a body that arrived as a string all stay text, so the editor
offered `payload.registrationId` while the running pipeline had one opaque
string to walk. A template path now descends into JSON text when segments
remain. It runs only after the ordinary walk finds nothing, so a real column
still wins; a path that *ends* at the text still binds the text, because
`{{.payload}}` asks for the column; and text that does not parse as an object or
array stays unresolved rather than half-read. gjson's `@fromstr` still works and
is no longer needed for the common spelling — which is what the editor's own
`getValByPath` has always done for its preview.

`db_lookup` also warns, naming the token, when a path resolves to nothing and is
bound as NULL; `execute_sql` already offered `onUnresolved: fail` for callers
that want it to be an error. The builder's "Matched"/"Missing" badge now tracks
the value a token resolves to rather than its presence in the field list, which
is a different question and was answering "Matched" for tokens the pipeline
bound as NULL. A `whereClause` is unchanged and still map-only: its cache-key
digest renders the same clause through a map-taking resolver, so widening one
without the other would make two messages share a cache entry.

### The dashboard and the workers page now say how big the machines are

Both screens could report utilisation and nothing else. The workers page drew
two rings — CPU and memory, as percentages — and the dashboard reported a count
of online workers. "80% CPU" is the same reading on a two-core box and a
sixty-four-core one, and neither screen mentioned disk at all, so a worker about
to fill the filesystem its metadata database lives on looked exactly like one
with a terabyte spare.

Workers now report capacity alongside utilisation: logical cores, total and used
memory, and the total and used size of the filesystem holding the data directory
(`HERMOD_CONFIG_DIR`, or `~/.hermod`). That disk and not every disk on the box —
it is the one a full volume stops Hermod on.

- **Workers page** — CPU, Memory and Storage columns, each a ring over the
  capacity it is a share of: "8 cores", "16 / 32 GB", "125 / 500 GB". Storage is
  new; the other two gained the size underneath. The rings gained a third
  pressure band at 90%, because the gap between a disk at 82% and one at 98% is
  the difference between next week's problem and tonight's.
- **Dashboard** — a Cluster resources row: cores, memory and storage totalled
  over the workers counted in "active". Totals rather than averages, since an
  average hides a node that is full beside one that is idle. The CPU share is
  weighted by core count, so a busy two-core box next to an idle thirty-core one
  reads as 6% rather than 50%.

Nothing invents a reading it does not have. A worker running an older release
reports no capacity, and both screens render that as an em-dash rather than a
zero — a cluster of machines with no CPU and no disk is a claim, and "we did not
measure" is the truth. Those workers are also left out of the cluster totals
entirely rather than averaged in as idle ones.

Five nullable columns are added to `workers` by the usual start-up migration.
An older release rolled back onto the database keeps registering workers and
keeps updating `last_seen`, CPU and memory; it simply stops refreshing the
capacity columns, which resume on roll-forward.

- **Mesh Health** — the third screen that describes a worker, and the one that
  described it worst. It carried a `memory` field holding a fraction in 0..1 and
  rendered it as `{node.memory.toFixed(1)} MB`, so a worker using 78% of its
  memory appeared as **"0.8 MB"**. It now shows the same CPU, Memory and Storage
  gauges as the workers page. Registering a mesh cluster used to throw the page
  away outright — a cluster carries no resource fields, and `undefined.toFixed`
  is a TypeError — which is now a no-reading row. "Avg CPU Load" was a plain
  mean over every row including those clusters, so the fleet looked idler the
  more of them were registered; it is now a core-weighted "Fleet CPU" over the
  reporting nodes only. An offline node keeps its capacity, which is still true,
  and loses its utilisation ring, which is not.

  `/api/infra/mesh-health` therefore replaces its `cpu` and `memory` fields with
  the same `cpu_usage`, `memory_usage`, `cpu_cores`, `memory_total_bytes`,
  `memory_used_bytes`, `storage_total_bytes` and `storage_used_bytes` the rest
  of the API uses. The UI is the only known consumer; keeping the old names as
  aliases would ship one figure twice under two spellings, one of which has
  already been read wrong.

Also fixed on the way through: on the MongoDB backend, `storage.Worker` decoded
`lastseen`, `cpuusage` and `memoryusage` while the writes used `last_seen`,
`cpu_usage` and `memory_usage`. Every worker read back with no heartbeat and no
usage, which the UI renders as permanently offline.

### An unsupported metadata store failed with an error about a missing import

Configuring a database Hermod does not keep its catalogue in produced:

```
failed to open database: sql: unknown driver "" (forgotten import?)
```

which names neither the setting that is wrong nor the value in it, and blames a
missing import that is not missing. The type simply fell off the end of the
switch that maps a configured type onto a driver, and the empty string went to
`sql.Open`.

`mssql` is what made this reachable rather than theoretical. The two places that
map a type onto a driver disagree about it: the settings API accepts it and
returns the `sqlserver` driver, while start-up does not accept it at all — so
the same configuration is a working one through the API and an obscure crash
from a config file. Hermod documents MSSQL as a source and as a sink, never as
the metadata store, and the database picker offers only SQLite, PostgreSQL and
MySQL, so start-up now refuses it by name and says what may be used instead.
Resolving the disagreement the other way — supporting SQL Server as a metadata
store — is a product decision, not a bug fix, and is deliberately not taken
here.

### A stateful transformation forgot everything on SQL Server

`workflow_node_states` is where a stateful transformation checkpoints what it
has accumulated, and where the engine reads it back when the workflow starts.
On SQL Server every write to it was rejected.

The statement had a spelling for MySQL and one for PostgreSQL and none for SQL
Server, so it fell through to the SQLite default — `INSERT ... ON CONFLICT ...
DO UPDATE SET state = excluded.state` — and SQL Server, which has no upsert at
all, answered:

```
mssql: Incorrect syntax near the keyword 'ON'.
```

The read side is an ordinary SELECT and kept working, so it returned nothing and
reported no error. A workflow came back from a restart with empty state and
looked exactly like one that had never accumulated any. The statement is a MERGE
now, like the two neighbouring upserts that already had one.

Nothing in the suite could have found this. Every test in the storage package
runs on SQLite, where the common query is the correct one by construction, and
the only place CI starts a live SQL Server is a sink test that never touches
node state — so the statement was well-formed Go, a valid string, and refused by
the only thing that could judge it. Two guards close that off: one fails the
build when a query written in SQLite-only syntax has no override for a dialect
that cannot parse it, and one drives the statement against a real SQL Server in
the integration job.

The `mariadb` override set went with it. Both places that choose a driver map
mariadb onto `mysql`, so nothing ever selected those three entries: they
duplicated the MySQL ones exactly and read like coverage that was not there.

## [1.11.0] — 2026-09-22

Workspace quotas are enforced for the first time — on PostgreSQL they had never
run at all. Two ways to crash the engine on a message it was fanning out are
closed. The failures that actually stop a workflow now raise an alert.

### Upgrading

**Workspace quotas begin refusing, and some workspaces are already over.**
`max_workflows` was only ever checked when a workflow was *created*, so the
editor's Save button — the one path the UI offered for putting an existing
workflow into a workspace — filled workspaces past their limit. On PostgreSQL
the check could not run at all, because the query reached the driver with its
placeholders unrewritten and every caller read that failure as "no quota to
apply". Both are fixed, which means a workspace that has been quietly over its
limit will start refusing the next admission.

Nothing is evicted: existing members stay, and a workflow already inside a full
workspace remains editable. Only *entering* a workspace is charged. If you have
quotas configured, compare each workspace's `max_workflows` against
`GET /api/workflows?workspace_id=<id>` before taking this release, so the first
refusal is not a surprise.

**Old dangling references are not backfilled.** Deleting a workspace used to
drop one row and leave every workflow, source and sink that referenced it
holding an id that no longer resolved — shown as a raw UUID in the Workspace
column, matched by no filter. Deletes clean up after themselves now, but this
release does not repair references left by earlier ones. To find them, compare
the `workspace_id` values in `/api/workflows`, `/api/sources` and `/api/sinks`
against the ids in `/api/workspaces`; clearing one is a save with the field
emptied, or `workspace_id=none` in the list filter to see what is unassigned.

**No schema change.** There is no migration, no new column and no backfill in
this release. Rollback is correspondingly cheap: `PUT /api/workspaces/{id}` and
`POST /api/workflows/batch/workspace` simply stop existing, and every
`workspace_id` this version writes is the same shape 1.10.0 already reads.

### A workspace quota was never enforced, and on PostgreSQL never could be

Workspaces cap how many workflows they hold and how much CPU, memory and
throughput those may request. The `max_workflows` cap was checked in exactly one
place — `CreateWorkflow` — and the only path the UI offered for putting an
existing workflow into a workspace was `PUT /api/workflows/{id}`, the request the
editor's Save button sends. That path never consulted it. A workspace created
with `max_workflows: 1` accepted three workflows, each answering `200`.

Underneath that, the check could not have worked on PostgreSQL anyway.
`GetWorkspace` called `s.db.QueryRowContext` directly instead of going through
`s.queryRow`, so it skipped `prepareQuery` and shipped the statement's `?`
placeholders to pgx unrewritten:

```
ERROR: syntax error at end of input (SQLSTATE 42601)
```

Every caller then treated a `GetWorkspace` error as "no quota to apply", so the
failure was silent and the quotas simply did not exist on a PostgreSQL
deployment. Nothing reported it because this package's tests run on SQLite,
where `?` *is* the native placeholder — the statement passes every unit test and
cannot execute in production. `saveSetting` and `UpdateNodeState` were written
the same way and were only safe by accident of a per-dialect override;
`sqlserver` has none for `UpdateNodeState`. All three go through the wrappers
now, and a guard test fails the build on any new bind-parameter query that
reaches `s.db` directly.

Admission is now decided in one place, charged only when a workflow's workspace
actually *changes* — so a workflow already inside a full workspace stays
editable, and leaving one is never refused. It also fails closed: a storage error
no longer admits the workflow unchecked. A refusal is `403` and a failure to
reach a decision is `500`, because collapsing the two tells an operator their
workspace is full when the database is merely down. Resource quotas are charged
on this path too — moving an already-running workflow into a workspace used to
enter the CPU/memory/throughput pool without ever passing the check
`ToggleWorkflow` applies at start.

### Deleting a workspace left everything in it pointing at an id that was gone

`DELETE /api/workspaces/{id}` dropped one row. Nothing cleared `workspace_id` on
the workflows, sources and sinks that referenced it — there is no foreign key to
cascade from — so each member kept a dangling reference. The workflow list
rendered the raw UUID where a name belongs, no workspace filter matched them
because the filter only lists live workspaces, and their quota checks quietly
stopped applying, since `GetWorkspace` now errored and every caller read that as
"no quota configured".

Deleting a workspace un-assigns its members first and records the count in the
audit log. They are moved out, not deleted. The trash icon in Settings →
Governance also asks first, naming how much is about to move; it used to delete
on a single click with no confirmation at all.

### A workspace could not be edited, and its limits were never shown again

The four quota numbers were set once, blind, in the create modal and then
displayed nowhere — the Governance table listed name, description and created
date. There was no `PUT /api/workspaces/{id}`, so correcting a wrong limit meant
deleting the workspace and making a new one, which un-assigned every member.

Workspaces are editable now, and the table shows all four limits with `∞` where
a limit is zero, which is what zero has always meant to the API. Creating one
also answers with the row that was stored: the handler used to echo the decoded
request body while each storage backend minted the id internally, so every
caller got `"id": ""` back and could not reference the workspace it had just
made.

### Moving a workflow into a workspace is now on the page that shows the column

The workflow list has always had a Workspace column and no way to set it. The
only route in was the editor's Workflow Panel — a drawer that starts closed —
then its Settings tab, then the Data Governance section: five steps, on a
different page from the one that shows you the answer.

The list's existing Batch Actions menu gained **Move to Workspace…**, backed by
`POST /api/workflows/batch/workspace`. Admission is charged per workflow rather
than once for the batch, so three workflows into a workspace with room for two
admit two and the third is reported rather than silently dropped. Clearing the
workspace is the same action with nothing selected, and is never refused.

### Sources and sinks had a workspace column that nothing could fill

Both carry `workspace_id` in the schema, both index it, and the storage layer has
always filtered on it. No form ever set it, and `ParseCommonFilter` never read
the query parameter — so the column, the index and the filter were all dead
weight, and only workflows could belong to a workspace.

Both editors now offer the field, both lists show it and can filter by it, and
`workspace_id=none` is the unassigned view — the one you need to find what is
still unorganised. A workspace remains an organisational and quota grouping, not
an access boundary: a workflow may still reference a source or sink from another
workspace.

### A sharded sink could crash the engine on a message it was fanning out

Four code paths read a message's metadata map by reference and indexed it with no
lock held, while every write to that map goes through the locked `SetMetadata`.
An unlocked read against a locked write is a race, and the runtime makes a racing
map read fatal:

```
fatal error: concurrent map read and map write
```

`OrderingKey` documented the unlocked read as safe on the ground that the caller
owns the message — taken off the buffer, not yet handed to a worker. That was
true of the dispatch path it was written for, and stopped being true when
`sinkWriter.pickShard` became a second caller. `pickShard` runs inside the
per-sink enqueue goroutines the runner fans out with `swg.Go`: one goroutine per
target, all holding the same message, while the sinks' workers write delivery
markers (`_hermod_failed_sink`, `_hermod_failed_at`) and trace lineage
(`_hermod_lineage`) back onto it. Sharding is enough to reach it — no
`shardKeyMeta` needs to be configured, because `OrderingKey` is the fallback
`pickShard` always takes.

The other three were the same shape: a transformation resolving a `meta.` or
`metadata.` path, and the PII discovery recorder reading a workflow ID.

All four now read through `MetadataValue`, which takes the read lock and — the
reason the reference read was reached for in the first place — still does not
clone the map. There is no cost left to trade against correctness, so a
module-wide guard test now fails on any new call site.

This is the same defect class as the tracing crash below, on the other map a
message carries.

### Tracing a workflow could kill the engine

Turning tracing on could take the process down with

```
fatal error: concurrent map iteration and map write
```

— an uncaught crash in `encoding/json`, reached from the trace recorder, which
systemd restarted the service from.

`ToMap` is how a message is snapshotted, and every caller either serialises the
result or hands it to another goroutine: a trace step written to PostgreSQL
under a five-second timeout, a live-viewer frame fanned out to SSE subscribers.
It copied only the top level, so each nested object in the snapshot was the same
map the live message holds. A transformation with a dotted `targetField` —
`customer.name` — walks into that nested map and assigns in place, so the write
landed inside a map `json.Marshal` was already iterating on the trace goroutine.

Concurrent map access is a runtime fatal error, not a panic, so the `recover()`
guarding that marshal in `internal/storage/sql` could never have contained it.
The wider the trace sample rate, the likelier the crash — the feature you reach
for when a workflow is misbehaving was the one that stopped it.

The same shallow copy affected CDC messages through their bytes rather than
their maps. A snapshot exposed the before/after images as a `json.RawMessage`
over the message's own slice, and `SetBefore`/`SetPayload` write back into those
slices in place, so a later write rewrote bytes an earlier snapshot still
pointed at. A trace step or a live-viewer frame could show content captured
after its own timestamp.

`ToMap` now returns a snapshot that shares no mutable state with the message it
came from. Messages of flat scalars — the common case — are unaffected, costing
the same time and the same allocations as before; a nested document costs about
290ns and 750B more by the time it has been encoded, which is what every caller
does with it next. `Data()` and `DataRef()` are deliberately unchanged: they are
the hot read path and they do not cross a goroutine boundary.

### Four of the five ways a workflow fails sent no notification

Of the engine states a failing workflow actually reaches, only one — an
`EngineStatus` containing `"error"` — produced a notification. The rest were
unreachable predicates.

The circuit-breaker alert tested `EngineStatus` for `circuit_breaker_open`,
which the engine never writes there. `recordFailure` in `pkg/engine/writer.go`
calls `setSinkStatus`, so an open breaker lands in the per-sink `SinkStatuses`
map; the only writers of the engine's own status are `setStatus` and
`SetEngineStatusUnless`, and none of their call sites passes that string. The
alert matched nothing in production, and its test passed because it hand-built
a status update the engine cannot emit.

A sink failing its health check leaves `reconnecting:sink:<id>`, and the stall
watchdog leaves `stalled`. Neither contains `"error"`, so the two most common
ways a workflow stops delivering were silent — including the case where a sink
is simply down and the workflow keeps retrying against it.

The supervisor's terminal state — *"automatic recovery is exhausted; manual
intervention required"* — and a failed automatic restart were written to the log
and nowhere else. That is the point at which a workflow will not come back
without someone acting on it.

A worker shutting down, and an operator stopping a workflow, reported nothing at
all.

All of these notify now. `notifyOnStatusChange` reads the per-sink map and names
the sink whose breaker opened or whose health check failed; the worker alert
fires once per process rather than once per workflow it happened to be running;
a *successful* automatic restart stays quiet, so a transient stall does not page
anyone. Alerts also carry a severity: `UINotificationProvider` wrote every alert
at `ERROR`, which would have filed a routine stop as a failure in the log table
and the UI's error view. Lifecycle events log at `INFO`, faults stay `ERROR`.

### Telegram dropped the alerts most worth sending

The Telegram channel posted `parse_mode=Markdown` with nothing escaped, and the
body carries raw Go error text. Those are full of Markdown's active characters —
`pq` names tables like `user_events`, drivers quote identifiers, workflow names
are whatever an operator typed. Telegram rejects a message whose entities do not
balance with `400 can't parse entities`, so the alert was discarded by exactly
the errors worth reading. Messages are HTML now with every interpolated value
escaped, which leaves `*` and `_` inert.

The webhook-style channels sent on `http.DefaultClient` — no timeout — on a
context with no deadline, inline on whichever engine goroutine raised the status
change, so a destination that accepted the connection and then went quiet
blocked the pipeline. They now use a bounded client and run off that goroutine
on a context detached from the caller's, and `StopAll` flushes before returning
so the shutdown alert is not raced by the process exiting. A provider failure
went to `fmt.Printf`; it goes to the logger, so a rejected token is visible
instead of looking like no alerts being due.

## [1.10.0] — 2026-09-22

Hermod can run a step of a BPMN process. Trace retention stops deleting other
workflows' history. A `switch` or `condition` node finally uses the cases the
editor has been showing you.

### Upgrading

**Two catalogue changes happen on start-up; neither rewrites a table.**
`autoMigrate` adds `after_hash` and `after_blob` to `message_trace_steps`, both
nullable. The trace sweep's index is replaced at the same time:
`idx_trace_ts(timestamp)` is dropped in favour of
`idx_trace_wf_ts(workflow_id, timestamp)`, which is what the now-scoped delete
matches. There is no backfill.

**Routing can change, and that is the fix.** A `switch` or `condition` node
could reach the engine as a list it read as empty — and an empty list is not an
error to anything downstream. It means "no case matched" to `switch`, and
"nothing to check" to a condition, which then returns true. Those nodes now
evaluate the cases you can see on screen, so a workflow that has been quietly
taking its default branch, or passing every message through a filter, will start
doing what its configuration says. Nothing needs re-saving.

**Trace storage can grow where tracing is on.** Retention is enforced per
workflow now, instead of letting the shortest window in the deployment decide
for every workflow, so one set to `365d` keeps 365 days where it may previously
have been purged on a `7d` workflow's behalf. Tracing is off by default
(`trace_sample_rate` 0), so this only applies where it was switched on. In
exchange, traces belonging to deleted workflows are reclaimed — nothing
reclaimed them before, on any release.

**Rolling back has one visible cost**, set out in full under *A message trace
now stores each payload once, compressed*: the previous release reads
`after_data`, which is NULL on rows this one wrote, so traces recorded in the
meantime show blank payloads until the newer binary returns. `HERMOD_TRACE_COMPRESSION=off`
stores readable JSON instead, and a database written under one setting stays
readable under the other.

### The palette and the guide said a list transformation fans out

Two different nodes answer to "foreach" and `transType` cannot tell them apart.
`TransformationForm` computes it as `data.transType || node.type`, so the
`foreach` **node type** and a `transformation` whose transType is `foreach` both
arrive at the guide as the same string. They do opposite things to the message
count: the node splits one message into one per item, while the transformation
expands a list onto the same record and stays a single record.

The guide was keyed on `transType` alone, so both were described as a fan-out
that "emits one record per item" — true of one, wrong for the other, and the
wrong one is the node most people reach for first. A pipeline built on that
description expects downstream nodes to run per item; they run once.

Guides are now keyed by the node's own `type` as well, checked first, and the
transformation is described as what it does: **Expand list**. The palette labels
match. `fanout` stays a live alias — the Go transformer registers it,
`TRANSFORM_CONFIGS` keys on it, and an imported bundle can carry it — so it gets
the corrected wording rather than being retired.

### Hermod can run a step of a BPMN process: the metis external-task source

Hermod already reached a [Metis](https://github.com/gsoultan/metis) engine two
ways — a sink that starts, correlates or signals a process, and a source that
polls its history. Both are one-way. Neither lets a process hand Hermod a piece
of work and wait for the answer.

The new `metis_task` source does. A service task marked with a topic is
published by the engine as work rather than called out to; this source locks it,
hands it to the pipeline as a message whose data is the step's variables, and
completes the task when the message is acknowledged — sending back whatever the
pipeline produced as the step's output variables. The process resumes at its
next node with them in scope. The engine publishes rather than calls, so a
worker behind any firewall that can reach the server can serve a step.

It maps onto Hermod's existing contract rather than adding to it. Acknowledging
means "completed"; a task the pipeline could not finish is simply never
acknowledged, so its lock lapses and the engine hands it to the next worker.
Redelivery belongs to the engine, which is why this source persists nothing and
is deliberately not `Stateful`.

**An acknowledgement is not always a success, and that is the part worth
reading.** Hermod also acknowledges a message it could not deliver but did
preserve: a node that failed, or a sink that refused, parks the message in the
dead-letter sink and then acknowledges, so the source stops replaying something
already kept. For a replication slot that is exactly right. Taken at face value
here it would complete the BPMN task, and the process would advance to its next
step — approving the payment, shipping the order — on work that is in fact in a
dead-letter queue. A parked message therefore fails the task instead, carrying
the reason the pipeline recorded, and an operator gets an incident.

The marker it reads is `_hermod_failed_at`. The engine stamps that on every
park, from either route into the dead-letter sink; `_hermod_dead_lettered` is
set on top of it only when a *node* failed. A first version of this guard read
`_hermod_dead_lettered` and `_hermod_validation_failed`, which passed its tests
and missed the case the guard exists for — a sink outage, where the message is
parked and acknowledged with no other sign it never arrived. An engine-level
test now pins which markers reach an `Ack`, so the next change to that path
fails here rather than in somebody's process.

Two more decisions are each covered by a test that fails when the decision is
inverted:

- **Acknowledging past the lock is refused, not attempted.** Past that instant
  the task may be held by another worker, and completing it would let two
  workers finish one step. The engine refuses it too, inside its transaction;
  the check here skips the doomed round trip and says which knob to turn —
  raise `lock_duration`, or lower `max_tasks`.
- **An unset `worker_id` is generated per source, not defaulted to a constant.**
  The engine authorises a completion by that id alone, so two pipelines sharing
  one can finish each other's tasks.

`variable_fields` narrows what goes back into the instance; leave it empty and
every field returns, including whatever the step was given. Reachable from the
palette, the source form and the wizard gate, with a reachability test that
builds the source from stored configuration and drives a real completion through
the factory.

### MongoDB and Pebble store a trace payload once too

The SQL backends stopped storing a trace payload once per step; these two had
not. Both were still keeping the shape SQL left behind in September 2026 —
`hermod.TraceStep` carries `Before` *and* `After`, and both were persisted, so
the payload chain went to disk twice — and neither deduplicated or compressed
anything. Two thirds of payload bytes in a realistic trace are byte-identical
to another step of the same message.

A trace is one document in both, so the fix is shaped differently from the SQL
one and is simpler: payloads live in a map keyed by content, and a step records
the key. **Dedup is inherent** — writing the same payload twice writes the same
map key twice, which is a no-op. There is no carrier row to elect, no cache to
consult and no race to lose, which is exactly the machinery the SQL backends
need because their steps are separate rows.

`Before` is reconstructed on read from the previous step's `After`, as it
already was in SQL.

Measured on a nine-step workflow with a realistic order row, against what the
previous shape would have written:

| | before | after | |
|---|---|---|---|
| MongoDB document (live server) | 5996 B | 1786 B | **3.36x** |
| Pebble value | 6096 B | 2121 B | **2.87x** |

It matters more in Pebble than the numbers suggest: `RecordTraceStep` there is
a read-modify-write of the *entire* trace, so the document is rewritten once
per node. Shrinking it shrinks every one of those rewrites, not just the last.

For MongoDB it also buys headroom against the 16 MB BSON ceiling a single
document has to live within — a long trace was three times closer to it than it
needed to be.

Documents and values written before this keep their maps inline and are read by
the same call, so there is no backfill and nothing to run on upgrade. As with
the SQL change, a payload key with nothing behind it reads as an absent payload
rather than inheriting its neighbour's.

The payload codec and the dedup cache moved from `internal/storage/sql` to
`internal/storage` so all three backends share one implementation rather than
three.

### Trace retention is finally per workflow

`trace_retention` is a per-workflow setting. The purge enforcing it was not.
`purgeRetention` looped over workflows and handed each one's cutoff to
`DELETE FROM message_trace_steps WHERE timestamp < ?` — a statement with no
workflow predicate. Three consequences, all of them live:

- **The shortest window in the deployment decided what every workflow kept.** A
  workflow set to `7d` deleted the traces of one set to `365d`.
- **On PostgreSQL it was irreversible.** Retention drops whole day partitions,
  and a partition holds every workflow's rows for that day. A `7d` workflow
  dropped a `365d` workflow's traces by `DROP TABLE`, which no retention setting
  and no `VACUUM` undoes.
- **It ran once per workflow per hour.** A thousand workflows meant a thousand
  full-table range deletes an hour, each leaving dead tuples behind.

`PurgeMessageTraces` now takes a `storage.TraceRetention` — a cutoff per
workflow, the set of workflows that exist, and whether that set is known to be
complete — and runs once per sweep. Each delete carries its own
`workflow_id`, so a window only ever decides its own workflow's traces. Whole
day partitions are dropped only below the floor no live workflow still needs,
so one workflow that keeps everything correctly blocks partition dropping for
the deployment rather than having its history reclaimed on someone else's
behalf.

`idx_trace_ts(timestamp)` matched the unscoped delete and is replaced by
`idx_trace_wf_ts(workflow_id, timestamp)`, which matches the scoped one. The
sweep becomes a range scan over one workflow's expired rows instead of a
sequential scan of the whole table; the wider key costs 6.6 bytes per step
(+1.6%).

#### Traces of deleted workflows are reclaimed at last

`DeleteWorkflow` deletes one row. A trace is only reachable through its
workflow, and no retention window is attached to a workflow that is gone — so
every workflow ever deleted left an unbounded pile of unreachable rows in the
largest table Hermod owns, and nothing ever removed them.

Deleting a workflow now deletes its traces, from both the single and the batch
delete path. This is driven by the Registry rather than cascaded inside
`DeleteWorkflow`, because `SetLogStorage` may point traces at a different
database from the one holding workflows; a cascade in the workflow store would
delete from the wrong place and silently leave the real rows behind. It is best
effort — a failure costs space until the next sweep rather than failing the
delete the operator asked for.

The hourly sweep also clears orphans, which is what reclaims the existing
backlog. It does that **only when it can prove it enumerated every workflow**:
it reads a paged list, and on a deployment with more workflows than one page
everything past the first page would otherwise look deleted and have its traces
swept. When the list is short the sweep says so in the log and skips that step;
everything else still runs.

A workflow whose window is unset, `0` or unparseable still keeps everything,
exactly as before. There is no safe default — a short one deletes traces nobody
asked to lose, and none at all restores the growth bug — so the only honest
move remains to keep the data and log why.

### A message trace now stores each payload once, compressed

`message_trace_steps` is the largest table Hermod owns — a row per node per
message — and it was storing the same bytes over and over. Most nodes do not
change the message: `workflow_start`, the source ingest step, the validator and
the router each record it verbatim, and a transformation node records its output
twice, once under its node id from the traversal and once under its type from
`doApplyTransformation`. Measured across a realistic nine-step workflow, **66.6%
of every payload byte in the table was byte-identical to another step of the
same message**. None of it was compressed either: a trace payload is well under
PostgreSQL's ~2 KB TOAST threshold, so it sat in the heap as raw JSON (measured:
0.01 MB of TOAST against a 127.84 MB heap).

Two new nullable columns fix both. `after_hash` identifies a payload by content
within one message, and `after_blob` holds it zstd-compressed. The first step to
carry a given payload stores the bytes; the rest store the hash alone, and
`GetMessageTrace` resolves them against the rows it is already reading — no
join, no second query. This is the same move as dropping `before_data`, one
level further: that took the table from two copies of the payload chain to one,
this takes it from one copy per step to one copy per distinct payload.

Measured on 20,000 traces of nine steps each, with realistic incompressible CDC
payloads:

|                                  | before    | after    |          |
| -------------------------------- | --------- | -------- | -------- |
| SQLite, whole database           | 171.33 MB | 80.20 MB | **2.14x** |
| bytes per step                   | 998.1     | 467.2    |          |
| PostgreSQL 18, the table itself  | 135.20 MB | 59.45 MB | **2.27x** |
| bytes per step                   | 787.6     | 346.3    |          |
| payload bytes on disk            | 94.85 MB  | 20.45 MB | **4.64x** |

Dedup is worth more here than compression is (2.05x against 1.42x on
PostgreSQL), which is the opposite of the usual intuition and the reason both
were measured rather than assumed.

#### Upgrading

Nothing to do. `autoMigrate` adds the two columns on start-up — both nullable,
so it is a catalogue change and not a rewrite of the largest table in the
database — and rows written before the upgrade keep their JSON in `after_data`,
which the reader still resolves. There is no backfill.

Rolling *back* is the direction to know about. The previous release reads
`after_data`, which is NULL on rows this one wrote, so it shows blank payloads
for traces recorded in the meantime; they reappear when the newer binary
returns. `currentSchemaVersion` was deliberately not bumped for this, because
refusing start-up would cost more than a gap in a diagnostic view — the
reasoning is recorded in full at `knownSchemaFingerprint`. Tracing is off by
default (`trace_sample_rate` 0), so the gap only exists where it was switched
on.

`HERMOD_TRACE_COMPRESSION=off` stores readable JSON instead, for an operator who
would rather keep the column legible in `psql` than have the space back. The
codec travels in the value rather than being read from configuration, so a
database written under one setting stays readable under the other.

### A trace step can no longer inherit a payload from its context

The engine's trace recorder preferred a payload cached in the context under
`LastTraceSnapshotKey` over the message's own, as an optimisation. It never
fired — both producers of that key are in the registry and neither context
reaches the engine, measured at zero hits across the repo's test suite — so this
removes nothing that ran.

It was removed rather than wired up because it could not be made safe. The
branch had no way to tell whether the cached payload belonged to the message in
hand, or to the moment being recorded; it would have filed one step's data under
another silently, which is the one thing a trace must not do. A caller that
genuinely holds the payload already passes it explicitly through
`RecordTraceStepSnapshot`.

No behaviour change: every trace records exactly what it recorded before.

### A switch or condition node ignored the cases the editor showed

A `switch` built in the workflow editor sent every message down `default`, and a
`condition` built there sent every message down `true` — whatever the user had
configured, and with nothing logged.

The two halves of the config disagreed about its shape. `RouterEditor.tsx` and
`FilterDataConfig.tsx` `JSON.stringify` their list before saving;
`SwitchConfig.tsx` and `ConditionConfig.tsx` hand the array over as-is, and
`updateNodeConfig` merges its argument straight into `node.data`, so the array
survives to the engine as `[]any`. The engine read only the string form, so the
type assertion failed and produced an empty list — and an empty list is not an
error to anything downstream. It means "no case matched" to `switch` and "nothing
to check" to `EvaluateConditions`, which returns true. A configuration the user
could see on screen was silently not there.

`evaluator.ParseObjectList` now reads either shape, and `switch`, `router` and
`condition` all go through it, so the editors no longer have to agree.
`SwitchConfig.tsx` reads both shapes too: it only understood the array, so a
workflow created through the API or restored from a bundle rendered with no
cases, and the next edit would have saved that emptiness back over the user's
configuration.

Existing workflows are picked up as they are — nothing needs re-saving.

### A condition compared a number as text the user never saw

Every read path normalises a field to what a JSON round trip produces, on
purpose — every transformation and mapping downstream is written against that
shape. The API then hands the browser that same number, and the sample panel
shows the user what `JSON.parse` gives back. But a condition formatted it with
`%v`, which is `%g`, which switches to an exponent above 1e6.

So a field holding `1704207845` was compared as `"1.704207845e+09"` while the
wire, the browser and the editor's own preview all said `1704207845`. Any id,
timestamp or amount wide enough to matter silently failed `=`, `!=`, `contains`
and `regex` — and nothing under a million drifted, so test data looked fine.
`>` and `<` were unaffected, which is why a switch could order rows correctly
and still never match one. Numbers now render exactly as JSON renders them.

Three more type gaps closed with it:

- **`=` on a number is numeric.** `>` compared a numeric field as a number
  while `=` compared it as text, so a field holding `100` was greater than
  `99.99` and simultaneously not equal to `100.00`. Exact text equality is
  still checked first, so nothing that matched before stops matching; the
  numeric path only adds a match between two spellings of one number, and only
  when the field itself is numeric — a string identifier keeps string
  equality, and `"007"` does not start equalling `"7"`.
- **An array or object field is searched as JSON.** `%v` spelled a decoded
  object `map[a:1 b:2]`, Go syntax that appears nowhere else in the product, so
  a `contains` against a jsonb column could not be written at all. Keys are
  sorted, so the rendering is stable across messages.
- **The editor's preview agrees with the engine.** `matchesCondition` is the
  client-side twin that the Test button and the switch preview run, and it had
  drifted: `not_contains` was not implemented and returned a flat `false`, the
  `eq`/`neq`/`gt`/`gte`/`lt`/`lte` aliases were not either, `Number()` turned
  an absent field into `0` so it compared greater than `-1`, and an RFC1123
  date sorted by weekday name. The Go table and the TypeScript table are now
  transcriptions of each other.

A `[]byte` field still compares as base64, which is what a JSON round trip
makes of it and what the sample panel shows; that one is pinned by a test
rather than changed, because changing it would put the engine and the preview
back into disagreement.

A `jsonb` column fetched by a `db_lookup` reached the pipeline as a string that
happened to contain JSON, so the document did not show up: the editor's preview
panel rendered one opaque line, **Flatten Result** produced nothing, a field
path into the document resolved to nil, and the message trace recorded the
whole thing escaped onto a single line. Nothing failed, so nothing said so.

The node was never the problem — the driver was. `db_lookup` reads through
`database/sql`, and pgx's `database/sql` driver hands a `jsonb` column over as
raw `[]byte`; the generic scan then rendered every `[]byte` as a string. The
same column fetched through pgx natively — `PostgresSource.ExecuteSQL`, and the
source's snapshot and polling paths — arrives as a map. One document, two
shapes, decided by which path fetched it, and only the string half was
unreachable. The editor's own SQL builder showed both: a query with no bound
arguments went through the source and displayed an object, and adding a `{{ }}`
token moved it onto the generic path and turned the same column into a string.

`sqlutil.ScanRows` now routes values through `RecordFromValues`, the rule the
MySQL and MariaDB sources have used since JSON columns were first decoded, so
the decision is made once and in one place. It stays deliberately narrow: only
a column the driver *itself* names `json` or `jsonb` is decoded. A text column
holding a JSON document is still text — deciding from content instead would
reshape every string that happens to parse. A driver that will not name its
columns is treated as having no JSON ones, so it cannot change a pipeline's
shape. This reaches `db_lookup` in both key-column and query-template mode, the
editor's SQL builder, and `ExecuteSQL` on the MySQL and SQLite sources, whose
preview had drifted from their own already-fixed data paths.

`batch_sql` needed the same fix applied by hand. It is the one database source
that does not read through its own driver's codecs -- it borrows a `*sql.DB`
from whatever source it delegates to and scans generically -- and it has two
such loops, which failed differently: `Sample` feeds the editor's Available
Fields, so the document offered no sub-paths to pick from, and the run loop
feeds the pipeline, so a sink mapping into the document resolved to nothing at
runtime. Its watermark is deliberately left on the undecoded value: the cursor
is compared against the column by the next query, and a decoded document
formats as `map[addr:map[city:London]]`, which would never match again.

Two consequences worth knowing. On SQLite there is no JSON type, but the
declared type is stored verbatim and reported, so a column declared `JSON` is
now decoded while a `TEXT` column holding the same bytes is not; that is pinned
by a test rather than left to chance. And sinks are unaffected in the other
direction — the PostgreSQL sink marshals a map back to JSON text for a
`json`/`jsonb` target column, so a lookup result written back out still lands
as a document.

`ScanRows` also ended a result set that failed mid-stream by returning the rows
it had and no error, so a caller could not tell "the table has two matching
rows" from "the connection dropped after two". It now returns the error.

PostgreSQL arrays had the same split, and it is the one that reads as missing
data. `int[]` and `text[]` fall to the same `default: var d string` case in
pgx's `database/sql` driver, so an array reached the pipeline as its text
literal — the string `{C-001,gift}` rather than a list. Once it is a string
every path into it resolves to nothing: a `whereClause` of
`cust_code = {{.tags.0}}` binds nil, the query matches no row, and the miss
policy passes the message through unchanged. The preview panel renders that as
"nothing at this path" and Advanced & Test as "Not Found" — one bug wearing two
labels, since both post to `/api/transformations/test`.

The parsing is pgx's own rather than a split on `,`. A PostgreSQL array literal
quotes elements containing commas, braces or quotes, escapes quotes inside
them, and distinguishes an unquoted `NULL` element from the quoted
four-character string `"NULL"`. A hand parser gets those wrong quietly, which
is the failure mode being removed, not a smaller version of it. Multidimensional
arrays flatten — `{{1,2},{3,4}}` becomes `[1,2,3,4]` — because that is what the
pgx-native path already does; it is pinned by a test so the dimensionality loss
is a known shared property rather than something discovered later on one path.

**`numeric` is deliberately left as text.** Converting it to a float64 would
propagate a loss rather than close a gap: measured on PostgreSQL 18.4, a
`numeric(40,20)` holding `1.00000000000000000001` marshals from `pgtype.Numeric`
at full precision on the native path, while a float64 flattens it to `1`, and a
38-digit integral value becomes `12345678901234568000000000000000000000`.
`evaluator.ToFloat64` already parses a numeric string, so comparisons work on it
as text today. The exact alternative — carrying it as a `json.Number`, which
renders identically to the native path — needs the evaluator's coercion helpers
to learn that type, so it belongs in its own change rather than inside this one.

A `db_lookup` aimed at a `batch_sql` source also built its statement in the
wrong dialect. `batch_sql` is a wrapper — queries plus a cron, delegating its
connection to another source — so `src.Type` is never the name of the database
the statement runs against. The hand-written switch had no case for it, so
placeholders fell through to `?` and PostgreSQL answered
`syntax error at or near "LIMIT" (SQLSTATE 42601)`, which reads as the
operator's SQL being wrong. `GetOrOpenDB` resolved the delegate correctly all
along; only the dialect did not. Identifier quoting was wrong the same way, and
would have been visibly wrong for a MySQL delegate. The dialect now comes from
`CanonicalDriver`, the one table that already knew every mapping — including
`yugabyte`, which was missing from that switch too, though `Placeholder` and
`QuoteIdent` both happened to know it independently, so it was a latent
inconsistency rather than a live bug.

Three more column types crossed the same gap, and this time the *native* side
was the wrong one. `time` and `interval` reached messages as the pgx structs
that carry them — `{"Microseconds":30600000000,"Valid":true}` — and `macaddr`
as base64, because `net.HardwareAddr` is a *named* `[]byte` type and the
`val.([]byte)` assertion those read loops used never matched it. None of the
three is a shape an operator can write a field path against or a sink can write
out, so they converge on the generic path's text rather than the other way
round.

The rendering is PostgreSQL's own, verified against the server rather than
recalled, because pgx's text encoder is close but not the same: it writes a
whole-second time as `08:30:00.000000` where the server says `08:30:00`, and
fourteen months as `14 mon` where the server says `1 year 2 mons`. The formatter
reproduces the server, including the rule that looks like a bug — PostgreSQL
pluralises on `n != 1` rather than on `|n| != 1`, so minus one year is
`-1 years`. All sixteen cases are pinned against real output.

A new integration test asserts the two read paths agree column by column across
eighteen types rather than one at a time, and requires the two deliberate
exclusions — `numeric` and `inet` — to *still* differ, so a stale exclusion
cannot quietly stop describing the code.

**A `db_lookup` key could silently return the wrong row.** The key is read out
of the message and bound as a SQL parameter, through the accessor that
normalises values to the shape a JSON round trip produces — which is right for
every other reader and wrong for this one. A `float64` carries 53 bits of
mantissa, so a `bigint` key of 9007199254740993 bound as 9007199254740992.
Measured against PostgreSQL 18.4: where no row has the rounded value the lookup
misses silently, and where one does — `2^53` and `2^53+1` share a float64 — it
returns *that* row instead. Snowflake-style and other 64-bit identifiers are
squarely above 2^53. `GetMsgRawValByPath` reads the value the message actually
holds for this one consumer; the normalisation everything else depends on is
untouched, and a path the direct walk cannot answer still falls through to the
full reader. It cannot rescue a value that was already a `float64` when it
reached Hermod — a message decoded from JSON lost those digits before any of
this ran.

### A date conversion refused a timestamp because the layout was narrower

`data_conversion`'s Date Format was the only shape a value was allowed to have.
The editor placeholds that field with `2006-01-02`, so a date-only layout over a
column holding `2026-09-22T07:26:07.173529602Z` is the configuration an operator
lands on first — and it failed the whole message with `extra text:
"T07:26:07.173529602Z"` over a value nothing about which was ambiguous.

The configured layout is now a hint. It is still tried first, so a node that
converts today converts to exactly the same instant and zone; when it does not
match, the value is read against the ISO-8601 shapes a source actually produces:
RFC3339 with or without a fraction or a zone, PostgreSQL's `timestamptz` and
`timestamp` text (including its short `+07` offset), Go's own `time.Time`
rendering, and a bare date. Every one of those layouts opens with a `YYYY-MM-DD`
date, and text that does not is refused rather than swept — `03/01/2026` has no
reading this can guess at, so it still fails under the operator's own layout
instead of converting to a plausible wrong date.

- **The instant is kept, never truncated to the layout.** A deadline at 07:26
  silently becoming midnight is worse than the error this replaces. Rendering
  belongs to the sink: a `date` column truncates on write, and a template's
  `.Format` picks its own shape.
- **A `time.Time` converts.** The shape needing no conversion at all was the one
  that failed: a driver's `time.Time` was rendered with `%v`, which produces
  Go's `String()` form, which no configured layout describes. Text handed over
  as `[]byte` fared worse — `%v` renders it as decimal bytes. Both are read
  directly now, so a row from a query path and the same row from CDC land on one
  instant.
- **A value that is not a date says so.** `cannot read "hello" as a date: it
  does not match the configured layout "2006-01-02", and is not an ISO-8601 date
  or timestamp` — naming both things that were tried, where `time.Parse`'s own
  message named the layout only by example.

## [1.9.1] — 2026-09-21

A message trace of a `pipeline` node now reads in the order the work happened.

### Upgrading

**Nothing to do.** No configuration changes, no migration runs, and no stored
trace is rewritten. Traces recorded before this release keep the ordering they
were written with; traces recorded after it get the corrected one.

**No data was ever affected by this.** Sinks received the right values before
the fix and receive the same values after it. What changed is how a trace reads.

### Fixed

- **A pipeline node no longer appears to delete the field it just added.** A
  node's trace step carries the node's output but was stamped with the moment
  the node *started*. For most nodes those are the same moment. For a `pipeline`
  transformation they are not: each step inside the pipeline records its own
  trace step under its transformation type, at a timestamp in between — so the
  node sorted ahead of its own steps while holding their finished payload. The
  message trace rebuilds each step's "before" from the previous step's "after",
  so the first step in the pipeline was shown as having been handed a field it
  had not computed yet, and its own "after", which correctly lacked that field,
  read as a deletion. Node steps are now stamped when the node finishes;
  duration still spans the whole node.

  The symptom reads as a data bug — "this node is returning stale data" — and
  sends you looking through transformers and caches for something that is not
  there. A single transformation cannot show it; it takes a pipeline, because a
  single transformation produces one sub-step with the same payload as its
  parent.

## [1.9.0] — 2026-09-20

Hermod can read and write a Kafka topic that an existing Confluent estate can
also read, and it decodes Avro with a decoder written here rather than an
archived one.

### Upgrading

**Nothing to do.** The whole feature is opt-in behind `format: schema_registry`
on a Kafka source or sink. A source or sink without it behaves exactly as it did
in 1.8.1 — same serialisation, same JSON-then-raw-bytes reading. No stored state
changes format, no migration runs, and no existing workflow needs editing.

One behaviour worth knowing before you opt in: once a source *is* configured for
a registry, an unframed record becomes an **error rather than a fallback**. That
is deliberate — the old behaviour would hand undecoded Avro to a sink looking
like a legitimate payload — but it means pointing the setting at a plain-JSON
topic fails loudly instead of quietly.

**The registry format is Beta, not GA.** Every registry in its tests is an
`httptest` stub, and a stub cannot disagree with you about subject naming,
compatibility checks or Confluent Cloud's authentication. Validate against your
own registry before putting data of record through it.

### Hermod can write a Kafka topic that a Confluent consumer can read

Hermod had a schema registry and could not talk to *the* schema registry. Those
are different things, and the gap was an adoption blocker rather than a missing
nicety: a Kafka estate running Confluent Schema Registry frames every record
with five bytes — a zero magic byte, then the schema's registry id as a
big-endian `uint32` — and a consumer that does not find them reads the record as
corrupt. A topic Hermod produced could not be read by ksqlDB, Kafka Connect or
any Confluent client, and Hermod could not be pointed at an existing Avro topic.

`pkg/infra/schemaregistry` speaks the registry's REST API and wire format.
`pkg/comm/formatter/schemaregistry` is a `hermod.Formatter`, which is the seam
the Kafka sink already exposes — so framing happens at serialisation, where it
belongs, rather than in a transformation whose output a sink configured with
`format: json` would re-serialise and destroy.

The schema registers once and its id is cached. Registration is idempotent at
the registry, so an eviction or a restart costs a round trip rather than a
duplicate subject version.

It is reachable from a stored workflow, not only from Go: a sink with
`format: schema_registry` builds it, and every key is validated when the
workflow is built rather than on the first message. The Kafka sink form carries
the fields; the source-side keys are API and bundle only for now.

Two bounds that are not optional, because the inputs are not trusted. The
schema-id cache is keyed by a value that **arrives on the wire**, so a hostile
producer chooses it: it is capped and evicts. The eviction is deliberately
*unordered* rather than LRU, for the reason `pkg/infra/evaluator` gives for the
same decision — an LRU lets whoever controls the key stream decide what stays
resident. Registry responses are size-capped too; the registry is a remote
Hermod does not control.

### Reading one, with a decoder written here rather than taken

Consuming is wired too: `format: schema_registry` on a **Kafka source** unframes
the record, resolves its schema id against the registry, and decodes the Avro
body. Once a decoder is configured an unframed record is an **error, not a
fallback** — the previous behaviour, try JSON and otherwise keep the raw bytes,
would hand undecoded Avro to a sink looking like a legitimate payload.

Decoding needs an Avro decoder, and `github.com/hamba/avro/v2` has three unfixed
denial-of-service advisories in exactly that path (GO-2026-5046/5047/5048,
CVE-2026-46385): the array and map decoders loop over an attacker-controlled
block count without re-checking the reader's error state, so a record declaring
up to `math.MaxInt64` elements followed by a truncated body pins a CPU core
until the process is killed. The module is **archived upstream** — every version
through v2.31.0 is affected and no fix is coming.

So `pkg/infra/avrodecode` is Hermod's own. Only the decoder is reimplemented;
hamba still parses schemas and still encodes, and neither is the affected path.
No new dependency was taken.

It avoids the bug structurally rather than by patching it. The decoder reads
from a byte slice already fully in memory — a Kafka record, not a stream — so
there is no deferred reader error state for a loop body to ignore, and running
out of bytes fails at the read. Then: no allocation is ever sized from a
declared count; collection sizes are bounded *cumulatively across blocks*, so
splitting a large collection into small ones evades nothing; nesting is
depth-limited so recursion ends on a bound rather than the goroutine stack; and
value size and total values per record are bounded.

The zero-width case is the one that defeats the obvious defence, and is called
out because it would otherwise look handled: a count cannot exceed the bytes
remaining *unless the item type is `null`*, which encodes to nothing. An array
of `null` is arithmetically consistent with an empty body at any count. Only the
absolute bound stops it.

The abuse cases are their own file. They include the advisory's own
`math.MaxInt64` block count under a wall-clock budget — "returns an error
eventually" is what the vulnerable implementation also does — truncation at
every byte offset of a valid record, out-of-range union and enum indices, a
`math.MinInt64` block count that has no positive magnitude to negate to, and a
200,000-level nesting bomb. Correctness is differential against hamba's
*encoder*, which is not implicated. The decoder is fuzzed: 11 million
executions, no panic, no hang.

Protobuf stays refused at construction in both directions. Its framing carries a
message-index array after the schema id that Hermod does not write, and an
Avro-shaped frame would produce bytes every Protobuf consumer misreads.

### Logical types decode to their meaning

All ten Avro logical types are interpreted rather than passed through as the
primitive underneath. The failure this prevents is quiet: a `timestamp-micros`
arrives as an `int64` of microseconds, lands in a bigint column, and nothing
looks wrong until someone reads a date.

`date` becomes a `time.Time` at midnight UTC; `timestamp-millis`/`-micros` a
`time.Time` in UTC; `local-timestamp-*` the same wall clock, unshifted, because
shifting a zoneless value by any offset changes what the record says. `uuid`
stays a string.

Three choices are deliberate rather than convenient. **`decimal` decodes to an
exact string** — the scale is part of the value, `1.10` and `1.1` are different
to a `NUMERIC` column, and a float or a `big.Rat` loses that. **`time-millis`
is a `time.Duration`**, not a `time.Time`: it is a time of day, and giving it a
date would invent information. **`duration` is not a `time.Duration`** — a
month is not a fixed length of time, so months, days and milliseconds stay
separate.

An unrecognised logical type falls through to the primitive, because the
annotation is advisory and refusing a record over one would break a topic that
is otherwise readable. A recognised one on the wrong primitive also falls
through: reinterpreting a string as an epoch turns valid bytes into a garbage
date, which is worse than leaving it alone.

`decimal` needed a bound the others did not. `big.Int.String` is superlinear in
digit count, so an unscaled value limited only by `MaxBytes` — 16 MiB — is CPU
exhaustion built from entirely valid bytes. The schema's declared `precision`
is the bound, being operator-supplied and a statement of how large the value
can be. The fuzz corpus now seeds all of these; 4.5M executions clean.

### The decode guard only covered one package

`pkg/infra/schema` has held two AST-walking guards that fail the build if an
Avro decode call appears, so the govulncheck exemption cannot silently stop
being true. Both glob `*.go` **in their own directory**, which was sufficient
while that package was the only importer of the library.

Adding a second importer ended that. Verified rather than assumed: with a live
`avro.Unmarshal` planted in the new formatter, both existing guards pass.

`TestNoPackageDecodesAvro` now walks the whole module, and was watched failing
on that same planted call before being kept. It also fails if the `hamba/avro`
import disappears entirely — otherwise the guard would quietly stop testing
anything and the exemptions in `scripts/govulncheck.sh` would become dead config
nobody notices.

## [1.8.1] — 2026-09-20

The cursor 1.8.0 could not close, and the two defects hiding behind it.

Ten of the eleven polling connectors that recorded a position before the
messages at that position were acknowledged were fixed in 1.8.0. The `file`
source was left on an exemption list with a reason attached, and the reason was
wrong: it said the fix needed end-of-file signalling across all four backends.
It did not. End of file is already signalled in two backend-independent places,
where the reader returns `nil`; the backends only list files and fetch bytes,
and row iteration sits above them.

The real question was which unit gets acknowledged, and a file is not an item.
It yields many rows, and a streaming reader cannot know a row is the last until
it asks for one more — so there is no row to hang the file's watermark on.

### Upgrading

**The `file` source may redeliver once.** Its stored watermark now means
*acknowledged* rather than *dequeued*, so the first start after upgrading
resumes from the last fully acknowledged file, which may sit behind where the
previous version left it. Some already-delivered rows can arrive a second time.
That is at-least-once behaving as documented, and sink-side idempotency is what
absorbs it.

**Stored state written by 1.8.0 or earlier still reads.** The watermark's format
changes from a bare Unix second to a `(modification time, name)` pair. An older
value has no name, which orders before everything in that second — so it
redelivers that second rather than skipping it. No migration, no manual step.

### The `file` source recorded a file as consumed when it was dequeued

`pop()` advanced `lastMTime` to a file's modification time the moment the file
came off the queue, before a single one of its rows had been delivered, and
`GetState` persisted that. One CSV file is thousands of rows in per-row mode, so
an interrupted run skipped the remainder of that file — and, because the
watermark is a timestamp rather than a position, every other file sharing its
modification time as well. Nothing errored.

The unit acknowledged is now the file. It is complete once it has been read to
the end *and* every row it produced has been acknowledged; until then the stored
watermark does not move past it. Files enter the watermark in dequeue order,
which is modification-time order, so the acknowledged-prefix rule in
`pkg/infra/ackwatermark` stops a later file that finished first from stepping
over an earlier one still in flight.

### A row cannot be identified by its message ID

The obvious way to count a file's outstanding rows is a map from message ID to
file. It does not work here. With `key_field` set — the normal parquet
configuration — a row's ID is the key column's value, so two daily exports of
the same table hand out identical IDs. The map reassigns the older file's rows
to the newer one, the older file can never reach "every row acknowledged", and
because the mark only advances across an acknowledged prefix the watermark
freezes for good: the source re-reads from the same point forever.

Each row now carries its file in a `_hermod_file_ack` metadata entry, read back
through the single-key accessor so it costs no allocation, and cleared on
acknowledgement so a redelivered ack cannot count twice.

This is invisible to a CSV test — CSV row IDs are `basename-<UnixNano>`, which
really are unique. Five passing tests preceded the parquet one that caught it.

### A timestamp is not a position

The scan kept files whose modification time was strictly after the watermark. So
once one file of a batch was acknowledged, its siblings were filtered out on the
next start. Files dropped as a batch land in the same second, and on a
filesystem with one-second mtime granularity they share the value exactly — the
ordinary case for a directory written all at once, not an edge of it.

The watermark is now a `(modification time, name)` pair, and the queue is sorted
by that same total order. Sorting by time alone also left files sharing a second
in whatever order the filesystem returned them, which meant the prefix the
watermark named was not necessarily the prefix that had been read.

### The contract gate looked at packages, not types

`ack_watermark_contract_test.go` decided a source was an offender if anything in
its package had a `GetState` and anything in its package had a no-op `Ack`.
`pkg/comm/source/file` holds `GenericFileSource`, which stores a watermark,
alongside `CSVSource`, which stores nothing and is quite right to have a no-op
`Ack`. Aggregating the two reported an offender that did not exist — and the
only ways out of that are an exemption for a source that is not broken, or
looking at the right unit.

It now examines each receiver type, including generic ones. The exemption list
is down to its one genuine entry, `googleanalytics`, whose `lastFetch` records
when the source last polled rather than what it consumed.

## [1.8.0] — 2026-09-20

A release about cursors and copies: work recorded as done before it was, and
work built for a reader that was never there.

Twelve polling connectors wrote down their position the moment they *fetched* a
page rather than when its messages were *delivered*. A page of a hundred items
counted as consumed before any of it had left the source, so a crash after the
first item lost the other ninety-nine — permanently, because nothing fetches
that window again. Ten are fixed. The Google Sheets source had said so out
loud for some time: its `Ack` carried the comment "Watermark is already updated
in Read for simplicity in this polling implementation."

The rest is allocation. A span object and a context to hold it, per message and
per node, with no TracerProvider installed and nothing to record them. A copy
of a message's entire metadata map to read one key from it, on the write path,
twice per message. And a panic below a node leaked every message that node had
produced, because the release was the last statement in the function rather
than a deferred one, and recovery skips exactly that.

### Upgrading

**Ten sources may redeliver once.** For slack, discord, twitter, instagram,
linkedin, tiktok, facebook, firebase, googlesheets and mainframe, the stored
cursor now means *acknowledged* rather than *fetched*. On the first start after
upgrading, a source resumes from the last acknowledged position, which may sit
behind where the previous version left the cursor — so some already-delivered
items can arrive a second time.

That is at-least-once behaving as documented, and sink-side idempotency is what
absorbs it. It happens once, on the first poll after the upgrade. Nothing is
lost either way; this is the direction the old behaviour could not fail in.


### Ten polling sources said a page was consumed the moment it was fetched

The sweep that fixed ten SQL and CDC sources to advance their stored cursor on
acknowledgement never reached the polling connectors. Twelve of them recorded
the cursor inside `Read`: a page of a hundred items was written down as
consumed before any of it had been delivered, so a crash after the first item
lost the other ninety-nine. Nothing fetches that window again. **At-most-once,
in connectors documented as at-least-once, with no error anywhere.**

Slack is the worked example: `Read` set `lastTimestamp` to the newest message
of the page it had just fetched, `GetState` persisted that, and `Ack` was
`return nil`. The Google Sheets source said so out loud — its `Ack` carried the
comment *"Watermark is already updated in Read for simplicity in this polling
implementation"*.

Ten are fixed: **slack, discord, twitter, instagram, linkedin, tiktok,
facebook, firebase, googlesheets and mainframe**. Each now records what it
emits and moves the stored cursor only behind messages that have been
acknowledged.

`pkg/infra/ackwatermark` is the shared mechanism. It holds emitted items in
order and advances across the acknowledged *prefix* only — not to the highest
acknowledged value, because acknowledgements arrive out of order when sinks run
in parallel and the highest would step over an item still in flight. An item
may also carry no cursor of its own, which is what a page-token API needs:
TikTok's cursor and Facebook's `since` address a page rather than an item, so
every item but the last carries nothing and the token is stored only once the
whole page is done.

Two sources are on a documented exemption list rather than fixed:

- **googleanalytics** is a false positive. `lastFetch` records when the source
  last polled, not what it consumed — it gates the poll interval and nothing
  filters the query by it.
- **file** is the same bug and is *not* fixed. `pop()` advances `lastMTime`
  when a file is dequeued, before any of its rows are delivered, and one file
  can yield thousands of rows in CSV per-row mode. The fix needs the reader to
  signal end-of-file across all four backends, so it is not the mechanical
  change the others were.

A contract test fails the build if a source gains a `GetState` and a no-op
`Ack`, and a second one fails if an exemption stops applying — an exemption
that no longer holds hides a regression in the one place nobody looks. The gate
earned itself immediately: a hand-written grep had found eight of these, and
the gate found four more.


### A panic below a node leaked every message it had produced

`processNode` recovers from panics in everything below it, deliberately, so one
bad node cannot take the worker with it. But the release of the messages the
node returned was the **last statement in the function**, not a deferred one —
so the recovery skipped it, and every message in that slice kept a reference it
would never get back: never returned to the pool, holding its payload for the
life of the process.

It is worst exactly where it hurts most. A fan-out returns one message per
array item, so a panic under a 4,000-item fan-out leaked 4,000 messages at
once. The release is deferred now, and runs whether the function returns or
panics.

Found while auditing the recovery paths rather than from a report, and the test
that proves it turned up a second thing worth knowing: `processNode`'s recover
handler reports the panic through `Registry.BroadcastLog`, so a registry that
panics *in* `BroadcastLog` panics again inside the deferred handler, where
nothing recovers it. The panic path is only as robust as the registry it
reports through.

### Spans and metadata reads that cost more than what they carried

Two per-message costs, both the same shape as the rest of the 1.7.0 work —
building something for a consumer that was not there.

**A span was allocated for every message and every node even with no
TracerProvider installed**, which is the default. otel has no way to ask "is
one installed", but it hands back the same default object until someone
replaces it, so identity answers the question: `tracing.Installed()` compares
the global provider against the one captured at package initialisation.
`tracing.StartSpan` returns the context untouched when nothing is installed,
and the span it hands back is the noop one already in the context — `End`,
`SetAttributes`, `RecordError` and `SetStatus` are all safe on it, so no caller
needs a branch.

The capture depends on nothing installing a provider from an `init()`. Nothing
in Hermod does, and `TestGateDetectsAnInstalledProvider` fails loudly if that
changes.

**Reading one metadata entry cloned the whole map.** `Metadata()` copies under
the read lock, and it must — handing out the live map would race with a
concurrent `SetMetadata` — but almost every caller wants one key
(`_outbox_id`, `_source_node_id`, `traceparent`, the delivery markers) and paid
for a copy of every other entry to get it: 11% of everything a workflow
allocated. `hermod.MetadataValue` does the lookup under the same lock. It lives
beside the interface because three packages had each grown a private copy of it
and a fourth was about to.

Per message through a real workflow, against the 1.7.0 baseline: **27.6
allocations in the engine alone** (was 50), and **60.6, 72.4 and 120.4 at 8, 32
and 128 columns** (were 116, 158 and 326).

The allocation budgets now refuse to run when a TracerProvider is installed in
the same test binary. Span creation is gated on one being present, so a
provider installed by an earlier test would quietly measure a configuration
production never runs in — the kind of order-dependence that makes a gate worse
than no gate.


## [1.7.0] — 2026-09-20

Two themes, and they turn out to be the same one.

The first is work that reported success without doing anything. Dry-Run Mode
returned "written" from a sink it never called, so the engine acknowledged the
message and a CDC replication slot advanced past a row nothing had written —
enabling the safety feature was how you lost the data. A condition whose regex
did not compile rejected every message in silence, so a typo in a filter was
indistinguishable from "nothing matched" while the workflow stayed green and
delivered none of its traffic. A Foreach node delivered its first item and
dropped the rest. Three S3 sinks were built with every field empty, because
their form wrote the keys the S3 *source* reads. `execute_sql` could do nothing
and report success. A Character Map node did nothing at all.

The second is work done for consumers that were switched off. A `Debug` line's
arguments are evaluated whatever the level then does with them, and one of
those arguments marshalled every message to report its size — twice over, once
for the process logger and once for a database logger that had no notion of
level and was persisting a row per message. The batching loop cloned every
payload to sum a total nothing reads unless batch-by-bytes is configured, which
it is not by default. Tracing spans built attributes for spans nobody records.
A healthy workflow rewrote its status rows every second, saying the same thing.
And under all of it, `GetValByPath` — the function beneath every
transformation, router condition and sink column mapping — marshalled the
entire row to JSON and parsed it back to read one field.

Both themes are the same failure: nobody was checking whether the work arrived
anywhere. So this release also adds the checks. An allocation budget per
message, gated in CI and mutation-tested, because the same log-line bug landed
twice and nothing would have caught a third. A condition's regex is validated
in the editor before the workflow is saved. A differential test for the new
MySQL bulk path, against a real server, because a fast path that writes
different rows from the slow one is worse than no fast path.

End to end through a real workflow: **+30% throughput, −69% bytes allocated,
−69% allocations**, and the MySQL sink writes an insert-only batch **8× to 47×
faster** depending on batch size. Parquet also becomes a source, and can drive
insert, update and delete in both directions.


### An allocation budget per message, gated in CI

Twice in this release a single log line quietly cost a third of everything the
pipeline allocated, because Go evaluates a call's arguments whatever the logger
then does with them. Neither was visible in a test, a lint or a review — only
in an allocation profile somebody happened to take. Nothing would have caught a
third.

`TestEngineAllocationBudget` and `TestWorkflowAllocationBudget` measure
allocations per message against a recorded figure and fail past +25%, in their
own CI step. They budget allocations rather than time deliberately: across
three measurement sessions the counts held within 0–2% while throughput swung
5–56% with machine load, so a time gate on shared CI hardware would be a flake
generator and this is not.

Both are mutation-tested — reintroducing the regression they exist for fails
them at every payload size and row width, and restoring it passes them. A gate
that cannot fail is decoration.

`TestEveryShortGuardedTestIsRunSomewhere` read only the *first* `-run`
expression in the workflow, so a second step running `testing.Short()`-guarded
tests would have been reported as running nowhere. It considers every `-run`
expression now, which is what its name already claimed — and it caught the new
budget tests before they were committed, which is the gate working.

### A healthy workflow rewrote its status rows every second, saying the same thing

The engine notifies on every status *write*, not on every status *change*.
`checkHealth` pings each sink once a second and calls `setSinkStatus` for every
one of them, and `SetEngineStatusUnless` publishes "running" over "running" —
each of which notifies. The registry's callback then writes a workflow row, a
source row and one row per sink, **synchronously, on the health-check
goroutine**. With two sinks that is 12 storage writes a second, per workflow,
for the life of the workflow, and the value written is almost always the one
already there.

The callback's own comment — "update status in storage as they change rarely"
— is the assumption it was written on, and it was not true.

The notifications themselves are left alone, deliberately. `BroadcastStatus` is
wired only to this callback and is the only thing that pushes per-workflow
status to the UI; unlike the dashboard, which has `runDashboardSampler` as a
floor, there is nothing behind it. Firing less often would freeze the editor's
live node metrics whenever the status strings happened not to move, which is
the healthy case. So the redundancy is absorbed at the storage boundary
instead: `statusWriteGate` remembers what each row holds and skips a write that
would store the same value.

A write that fails is un-recorded so the next tick retries it. Recording a
value storage had refused would drop that status permanently — the UI would
show the previous one for the life of the workflow, which is the opposite of
what a status row is for.

Not changed: `SetEngineStatusUnless` returns true when it *wrote*, not when it
*changed*. That reads like the bug, and it is what makes the engine notify on
an unchanged status — but it is what the method documents and what its test
pins, and the notification it produces is load-bearing for the UI. The waste
was never the notification; it was the writes behind it.


### Per-message tracing spans built attributes nobody read

`writeToSink` already deferred its span attributes behind `IsRecording()`.
Three more sites did not: `RunWorkflowNode` (per node, per message),
and the two `source.receive` spans in the registry's multi-source reader and
the engine's runner. With no TracerProvider installed — the default — that is
four or five attribute values, a slice and an option wrapper built per message
for a span that goes nowhere. `trace.WithAttributes` was 8.7 allocations a
message at 32 columns and is now absent from the profile entirely.

The two `source.receive` spans stamp the message with `tracing.Inject`, which
depends on the span context rather than on its attributes, so a non-recording
span stamps exactly as before. `TestSourceReceiveSpanStillCarriesItsAttributes`
is the guard, alongside the existing one for the write span.

`EvaluateConditions` also stopped formatting both sides of every condition
through `fmt.Sprintf("%v", ...)` before it knew which operator it was applying,
so a numeric comparison no longer pays for two strings it never reads: 250ns
and 5 allocations down to 165ns and 3. `stringify` has to agree with `%v`
exactly — a condition is a filter, so a formatting difference is a data
difference — and is held against it over NaN, the infinities, the 1e21
exponent threshold and float32 widening.

Allocations per message through a real workflow are now 89, 101 and 149 at 8,
32 and 128 columns, against 116, 158 and 326 before. Part of that drop is not
a speedup: the benchmark's own source fixture was formatting column names and
values per message — 64 `Sprintf` calls a message at 32 columns — which
inflated every figure and buried the pipeline's costs under the harness's. It
builds them once now, so the numbers measure what they claim to.

Not done, deliberately: the single field/operator/value condition form still
builds a slice and a map per message, about 4% of the total. Avoiding it means
handing callers a cached slice they could mutate, and one workflow's filter
silently rewriting another's is a worse failure than the allocation.

### The MySQL sink wrote one statement per message

`WriteBatch` opened a transaction and then executed one statement per message,
so a 2,000-row batch was 2,000 round trips. An insert-only batch into a single
table now goes as multi-row `INSERT ... VALUES (...),(...)`.

Against MariaDB 11.4 in a local container: **8.1x at 100 rows, 27.5x at 500,
46.9x at 2,000** (5,289 -> 42,579, 7,364 -> 202,567 and 6,571 -> 307,933
rows/s). The old path plateaus around 6,000 rows/s whatever the batch size
because it is round-trip bound rather than CPU bound — and that is measured on
localhost, so over a real network the gap is larger, not smaller.

`classifyBatch` is conservative by construction, mirroring the Postgres sink's:
the bulk path is taken only where per-row ordering cannot be observed, and
anything it cannot establish falls back to the ordered path. It declines a
batch under 50 rows, without mappings, using soft delete, with an operation
mode other than auto/insert, routed per message, or containing anything that is
not an insert.

One condition has no Postgres equivalent. `upsertMapped` drops an identity
column whose value is empty, *per message*, so two messages in one batch can
contribute different column lists — and emitting those as a single multi-row
INSERT would shift values into the wrong columns, with no error. The shape is
established from the first row and the batch is refused if any later row
disagrees.

Guarded by a differential against a real server: the same batch written both
ways must produce identical table contents, including last-wins on a key
repeated within one batch, and including a batch large enough to cross a chunk
boundary.


### A healthy pipeline wrote one database log row per message

`DatabaseLogger` had no level filter at all. Moving the per-write success line
from `Info` to `Debug` — done to stop a healthy pipeline producing an unbounded
log stream — silenced the process logger and changed nothing here: every
`Debug` line was still built and buffered for the `logs` table. Sampling was
the only brake, and it is off by default.

It is worse than a log-volume problem. The engine skips building a `Debug`
line's arguments only when the logger can say the level is off, and a logger
that cannot answer is assumed to want the line. `DatabaseLogger` could not
answer — so the payload measurement in that line marshalled **every message's
data map to JSON**, per message, to report a size for a row nobody reads. At 32
columns that was 754k allocations on top of the logger's own 295k, together
about 30% of everything a workflow allocated.

`DatabaseLogger` now honours `HERMOD_LOG_LEVEL` and reports `DebugEnabled()`.

Two more per-message costs went with it:

- **`ParseConditions` re-parsed its JSON for every message.** A condition node
  calls it before evaluating anything, so the same bytes were unmarshalled for
  the life of the workflow to produce the same answer: 1,126ns and 24
  allocations a message, now 117ns and 5. The parse is cached per distinct
  config, bounded and evicting, and the result is copied out so one workflow's
  filter cannot reach into another's.
- **A pooled message kept whatever it grew to.** `clear()` empties a map but
  keeps its bucket array, and re-slicing a buffer to `[:0]` keeps its capacity —
  which is the point of pooling, but it meant a single 8 MB payload or one
  10,000-column row pinned that footprint in the pool for the life of the
  process. Ordinary messages still reuse their allocation; anything past 1 MiB
  of buffer or 512 map entries is handed back.

Cumulative, end to end through a real `source -> condition -> mapping -> sink`
workflow, against the same baseline as the previous entry: **+30% throughput,
-69% bytes allocated, -69% allocations** (geomean over 8-, 32- and 128-column
rows; +71% throughput and -75% allocations at 128 columns). Throughput reads
between +30% and +50% depending on machine load; the allocation figures are
deterministic across runs.

The traversal's goroutine-per-node model was **not** changed. An earlier
reading of the engine profile put 75% of CPU in scheduler wait and blamed it —
but the engine benchmark runs no workflow, so it never exercised the traversal,
and in the workflow profile those symbols are mostly idle threads rather than
contention. Measured properly the whole traversal is about 2% of CPU, so the
code that owns the fan-out ownership contract was left alone. `Traverse` no
longer spawns a goroutine only to wait for it immediately.


Reading one field no longer costs a whole row.

`evaluator.GetValByPath` — the function under every transformation, router
condition and sink column mapping — marshalled the **entire** data map to JSON
and parsed it back with gjson to extract one field. Reading a field was
therefore O(row), and a sink with N mapped columns was O(N x row): 17.9us and
294 allocations for one field of a 128-column row, 106us and 1,763 allocations
to resolve a six-placeholder template. Twelve sinks resolve their column
mappings this way, at 44 call sites.

It now walks the map and normalises only the leaf, which is flat in row width:
32ns and one allocation, whatever the row. The round trip was not pure overhead
— it is what turns an `int` into a `float64` and a `[]byte` into a base64
string, and everything downstream is written against that shape — so the fast
path is held against the old implementation, kept verbatim as an oracle, over a
matrix of rows x paths, and falls back to gjson for anything it cannot
reproduce exactly.

Four more of the same shape, each a cheap number computed the expensive way and
then discarded, all found by allocation profile rather than by reading:

- The batching loop cloned every message's payload to add its length to
  `batchBytes` — a total nothing reads unless `batch_bytes` is configured, which
  is not the default. 1.86 GB of the 4.9 GB a 150k-message benchmark allocated.
- The per-write success log is at `Debug` and the default level is `Info`, but Go
  evaluates a call's arguments regardless, and one of them measured the payload —
  which for a message carrying a data map means marshalling it to JSON. 0.94 GB,
  produced and thrown away. Guarded by a level check now; `Payload()` also gained
  a `PayloadLen()` that reports the size without copying the bytes.
- A payload that cannot be a JSON object — a CSV line, a text body, a protobuf
  frame, which is every message from a file or queue source — took three decode
  attempts to establish that, one of which copied the whole body into a string to
  look at its first character. 0.83 GB.
- The trace propagator cloned the message's whole metadata map to read one
  header, twice per write.
- A regex router condition called `regexp.Compile` once per message: 1,931ns and
  69 allocations against 294ns and 4 with the pattern cached. The cache is
  bounded and evicts, because a condition value containing `{{ }}` is resolved
  against the message's own data first — so the pattern can be attacker-derived.

End to end through a real `source -> condition -> mapping -> sink` workflow:
**+19.8% throughput, −56.5% bytes allocated, −48.5% allocations** (geomean over
8-, 32- and 128-column rows, benchstat n=7, p=0.001). Numbers and method in
`BENCHMARKS.md`, which gains a workflow-level benchmark — the existing engine
benchmark runs no workflow at all, so it never touched the evaluator and could
not see any of this.

The write side got the same treatment. `SetValByPath` marshalled the map,
`sjson`-set one field, unmarshalled it all back, then cleared the map and
refilled it: 44us and 694 allocations to write one field of a 128-column row,
now 731ns and 2. Its fast path is narrower than the read side's, because the
round trip there also JSON-normalises every *untouched* value in the map — so
the targeted write is taken only when the map is already all-JSON-native,
which is exactly when that side effect would have changed nothing. Anything
else still goes the long way.

The parity matrix for it (8 map shapes x 34 value-and-path cases) caught sjson
and `json.Marshal` disagreeing about `[]byte`: sjson writes the literal string
where `json.Marshal` writes base64. The fast path now handles only value types
it has been proved equivalent for.

`SetValByPath` has no production caller — its only caller is a test-only
wrapper in `internal/engine/registry/registry_routing.go` — so nothing in a
running pipeline was paying that cost. It is exported from `pkg/`, which is
why it was made fast rather than deleted.

### A condition whose regex does not compile no longer drops every message in silence

`EvaluateConditions` starts `match` at false and swallowed the compile error, so
a pattern that does not compile is not a condition that matches nothing — it is
one that rejects *everything*, for ever, with no error and no log. A typo in a
router filter was indistinguishable from "nothing matched" while the workflow
stayed green and delivered none of its traffic. Same shape as the `7d` retention
parse that silently switched off the trace purge.

It is now caught in three places: the editor's validation flags it as an error
before the workflow is saved, the node fails loudly at run time so the engine's
normal failure path dead-letters the message, and the condition parser is shared
between the two so they cannot drift. A pattern containing a template token is
left alone — it is resolved per message, so there is nothing to judge up front.

### Trace recording can no longer take the process with it

Recording a trace step spawned a goroutine and armed a five-second timer, per
node, per message, with nothing bounding either. That costs nothing at the
default `trace_sample_rate` of 0 — but tracing gets switched on precisely when a
workflow is busy, and a five-node graph at 50k msgs/s is 250k goroutines and
250k timers outstanding against a recorder writing to PostgreSQL. Recording now
has a fixed number of slots and drops a step it cannot place, counted by
`TraceStepsDroppedCount()`. `internal/engine/registry` already made this call for
its own trace recording; the engine now matches it.

### Fixed: span recording in tests only worked for the first test that asked

`recordSpans` built a `TracerProvider` per test. otel's global tracer takes its
delegate exactly once per process and the engine's tracer is package-level, so
the first test to call the helper bound it and every later one silently recorded
nothing — surfacing as "no source.receive span was recorded; spans seen: []",
which reads like a defect in trace propagation rather than a broken fixture.
Reproducible on the old helper with `-count=2` on a single test.


A parquet file can now drive insert, update and delete, in both directions.

Parquet was write-only and operation-blind. There was no parquet source at all —
the generic file source parsed `raw` and `csv`, so a `.parquet` object arrived as
a block of bytes — and the `s3-parquet` sink wrote `msg.Data()` and nothing else,
so a delete landed as a row indistinguishable from the insert of the same record.
Replaying such a file re-created rows that had been removed upstream, and nothing
in the log said so.

The file source gains a `parquet` format. It reads column-wise in chunks of 1,024
rows and transposes them, so the file's own schema is whatever the producer wrote
and nothing is compiled in; it works over every backend the source already has
(local, HTTP, S3, FTP, SFTP). `op_field` names the column carrying the CDC
operation — spelled out or as Debezium's single letters, defaulting to
`operation` — and `key_field` names the column that becomes the message ID, which
is what a sink without column mappings targets the row by. A file with no
operation column is read as all inserts, which is what a plain data file is.

Two failures are refused rather than absorbed. An operation value the mapping
does not recognise stops the read instead of falling back to "insert", because a
misspelt `delete` that quietly becomes an insert is a row that comes back. And an
update or delete with no `key_field` configured is refused, because the synthetic
per-row ID it would otherwise carry produces a statement that matches nothing and
still reports success. Nested and repeated schemas are refused too: their values
do not line up one-per-row with the flat columns beside them, and reading them as
if they did would shift every later column onto the wrong record.

The `s3-parquet` sink writes the operation back out, into a column named by
`operation_field`. It is materialised from the envelope only when a column was
set aside for it, so a schema written before this keeps producing exactly the
columns it always has; a value the pipeline computed itself is left alone; and a
column named explicitly but absent from the schema fails at construction, while
the operator is still looking at the form, rather than silently dropping every
operation.

### Three S3 sinks that could not be configured from the editor

Found while wiring the above, all the same defect: a gate keyed to a name nothing
writes.

`S3SinkConfig` writes `s3_region`, `s3_bucket`, `s3_key` — the keys the S3
*source* reads. Both the `s3` and `s3-parquet` sink factories read `region`,
`bucket`, `key_prefix`, `access_key`, `secret_key` and `endpoint`, so an S3 sink
configured from the editor was built with every field empty, and SinkWizard's
Next button could never enable. The form now writes the keys the sink factory
reads.

The `s3-parquet` sink also had nowhere at all to put the parquet schema it cannot
write a single row without, and its requirements entry was keyed `s3parquet`
while every sink of that type is `s3-parquet` — so the gate that would have
caught the mismatch never ran. It now has its own form, and the entry is keyed by
the type sinks actually have.

The elasticsearch sink was gated on a `url` key neither its form nor its factory
has; both use `addresses`.

`sinkConfigCoverage` promised a check comparing the keys each form writes against
the keys its type is gated on, and described it in a comment, but no such check
existed — which is how all of the above survived. It exists now, along with one
that every requirements entry is keyed by a type some sink can actually have.


### Fixed — the workflow's Reliability Policy mostly did not do what it said

Four settings sit under Reliability Policy in the editor. The dead-letter sink
worked. The other three did not, and one of them destroyed the data it was
meant to protect.

**Dry-Run Mode consumed the source.** The dry-run branch returned "written"
from the sink write, so the engine acknowledged the message — which for a CDC
source is the replication slot advancing past a row nothing had written
anywhere. Enabling the safety feature was how you lost the data. It also sat
*below* the safe-mode and failed-validation diverts, both of which write to the
dead-letter sink, so a "dry" run performed real writes against a real
destination. A dry run now writes nowhere, the DLQ included, and acknowledges
nothing: the message stays on the source and comes back on the next read. It is
no longer counted as a sink failure either, so a preview cannot trip a circuit
breaker on a sink it never called, and the stall watchdog stands down for its
duration — outstanding work that never completes is the mode working, not a
wedge. The one exception is a resumed message, which has no source row left
holding it; declining to park that would destroy it rather than preserve it, so
it is parked and the log says why.

**Saving the policy did not reach the running engine.** The worker decided
whether to restart a workflow by comparing its name, vhost, dead-letter sink and
graph — and nothing else. Dry-Run Mode, Prioritize DLQ, the DLQ threshold and
all three retry settings were therefore inert on a running workflow: the editor
showed the Dry-Run badge while the engine carried on writing to production, until
something unrelated — a node edit, a failover, a stall recovery — happened to
restart it. Every field the registry reads when it builds an engine is now part
of that comparison, in one function that says so.

**The DLQ alert threshold was never evaluated.** The check lived inside the
engine's status-change callback, but dead-lettering a message only incremented a
counter; it changed no status, so the callback never ran. A pipeline parking
every message it received reported "running" and stayed silent. Crossing the
threshold is now an event in its own right, raised once by the message that
crosses it — once, because the count only climbs, and firing per message past
the line would have the registry write workflow, source and sink status rows to
storage for each one. The alert also no longer claims the queue holds N
messages: the count is the engine's own and resets on restart, so it says
"dead-lettered N since it started". The two tests covering this re-implemented
the registry's logic inside the test body and asserted on themselves, so they
could not fail when the real path broke; they now call it.

**Drain DLQ raced the read loop.** The button swaps the engine's source for a
priority wrapper under one lock while the pipeline reads and acknowledges
through the same field under none. The source is now read through a single
guarded accessor, on its own mutex rather than the engine-wide one, so the swap
cannot serialise the pipeline behind it.

**The editor guessed which sinks it could drain.** Whether "Prioritize DLQ on
startup" is available depends on the dead-letter sink being a type Hermod can
also read as a source, and the editor answered from a literal list of 25 sink
types. It had drifted both ways: four types it advertised are not sources, so
the checkbox was offered and the workflow then refused to start, and nine that
work were missing, so the checkbox was disabled and the feature unreachable.
The factory owns the list now and the editor asks it over
`GET /api/sinks/capabilities/dlq-recovery`, the same shape as the two-phase
capability endpoint. A test reads the case labels out of both factory switches
and fails if either moves without the list — which is how `ftp` and `s3` were
found missing and `scylladb`, a source that is not a sink, found in it.

Finally, the editor's "Dry-run (Full Execute)" menu item sent `dry_run: true` to
`/api/workflows/test`, a handler that decodes only `workflow` and `message` and
a simulation that never writes to a sink regardless. It did exactly what "Run
Simulation" does and promised an execution that never happened, so it is gone.
Running the real pipeline without writing is Dry-Run Mode, in Settings.


### Fixed — a Foreach (Fan-out) node fanned out into nothing

`ForeachNode` split a message into one per array item and returned all of them.
The traversal carried one message per node — a single slot per node id, and a
node fires once — so it delivered the first and silently dropped the rest. A
three-line order wrote one row and the workflow reported success.

Paired with a `collect` node it was worse than partial: collect waits for
`_fanout_total` items before it emits, and only one ever arrived, so the group
never completed and the sink was written to **zero** times, for every message,
with nothing in the logs.

Each extra fan-out message now walks everything downstream in a traversal of its
own, and that traversal's routed writes, inline-delivery and dead-letter
outcomes are folded back into the original — so acknowledgement still reflects
what happened to every item. The extras are walked one at a time rather than all
at once: an array field is upstream-controlled, and a goroutine plus a pooled
traversal per element turns a large array into a memory incident.

`ForeachNode.Execute` had full unit coverage and the traversal had its own
tests; nothing ran the two together, which is exactly where the messages were
being thrown away. The tests now start at the registry and assert on what the
sink received.

### Fixed — a fan-out cost memory in proportion to the square of the array

`Message.Clone` deep-copies every data value, and the foreach node cloned once
per item — so each of the N messages carried its own copy of the whole
N-element array it was iterating. Measured for a single message:

| array items | allocated | time |
| --- | --- | --- |
| 100 | 3.64 MB | 1.7 ms |
| 1,000 | 353 MB | 102 ms |
| 4,000 | 5.64 GB | 3.6 s |

Doubling the array quadrupled the memory. One 4,000-line order was enough to
exhaust a 7 GB runner, and the node had no bound at all — the width of a fan-out
was decided by an upstream row.

The node now clones one base, removes the iterated array from it, and clones
that per item. The N-1 items a given message never reads were the entire cost:
4,000 items went from 5.64 GB to 8.41 MB and from 3.6 s to 4.5 ms, 671x less
memory and 813x faster. A fanned-out message therefore no longer carries the
source array, only its own `_item` and `_index`; **Carry the source array on
every message** opts back in, and back into the old cost.

`maxItems` bounds the width, defaulting to 10,000. Exceeding it **fails** the
node with an error naming the actual length, the cap and the setting that raises
it — so the message dead-letters rather than fanning out part of itself.
Truncating would have been a partial write to every downstream sink with nothing
to distinguish it from a short array, which is the failure this whole change set
is about. Both settings are in the node's editor.

A nested `arrayPath` is removed at its own level: dropping `order.lines` by its
first segment would have taken `order.id` with it.

### Fixed — nine node types opened a settings panel with no editor in it

`WorkflowNodeSettingsModal` chose what to render from a literal list of node
types, and the list had drifted from the config registry. `foreach`, `collect`,
`wait`, `join`, `circuit_breaker`, `approval`, `log`, `deduplicate` and
`multicast` all have a registered editor and none of them was on it, so clicking
one of those nodes gave a title, a Remove button and nothing else.

For foreach that made the node impossible to use: `arrayPath` is required, there
was no field to type it into, and workflow validation then flagged the node as
unconfigured with no way to act on it. The modal now reads the registry, so
registering an editor is all it takes for a node type to be configurable.

### Fixed — schema propagation read a config shape the editor does not store

`useWorkflowInitialization` hydrates a saved node as
`data: { ...node.config, ref_id }` — the config is spread *flat* onto `data`,
which is why `TransformationForm` passes `config: selectedNode.data`. Schema
propagation in `useNodeContext` read `node.data.config`, so for every workflow
loaded from storage it read an empty object and contributed nothing: a
`targetField` set on any upstream transformation never appeared in Available
Fields. It now reads the flat shape, keeping the nested one as a fallback for a
node built in memory.

### Fixed — Available Fields stopped at a fan-out node

Schema propagation in the editor knew about `targetField` and pipeline steps and
nothing else, so everything downstream of a foreach node listed the source's
columns and no way to address the item. It now offers `_item` and `_index` past
a `foreach` node — including the element's own fields, read out of the upstream
sample — the collected batch and `_count` past a `collect` node, and the
materialised array past a foreach/fanout transformation. It also *removes* the
array a foreach consumed, since the node no longer carries it: offering `lines`
downstream of the split would offer a path that resolves to nothing at run time.

These paths are deliberately not `after.`-prefixed the way a transformation's
`targetField` is: the engine writes them with `SetData`, and
`GetMsgValByPath` reads the data map before any CDC envelope, so `_item` is what
resolves at run time on a CDC message too.

### Fixed — one editor, two different foreach nodes, one description

`ForeachConfig` serves both the `foreach` node type and the foreach/fanout
*transformation*, and described only the first. A user who took **Foreach /
Fanout** from Common Transformations was told downstream nodes would run once
per item and that `_item` and `_index` would be there; that path splits nothing
and adds neither. It now describes the node it is actually editing, points at
the other one, and exposes the transformation's own settings — result field,
item path, index field, limit and drop-when-empty — which were reachable only by
hand-editing a bundle.


### Fixed — a Character Map node did nothing

The editor's Operation select wrote the chosen operation under `op`. The node
read `operations` and `operation`, and never `op`, so its operation list came out
empty, the loop applied nothing, and the field was written back exactly as it
arrived. A green node, no error, nothing in the logs — and since the editor is
the only way to build a Character Map node, that was every one of them.

The node now also reads `op`, which repairs existing nodes without touching
them, and resolves the keys in a fixed order — `operations`, then `operation`,
then `op` — so a config holding more than one behaves the same way every time.
The editor writes `operation` from now on and clears the stale `op` as it goes.

The node had no tests at all, which is how a selector that was wired to nothing
survived. It has them now, including one that pins every operation the editor
offers to one the node implements.

### Added — one `data_conversion` node converts several fields

A `data_conversion` node held one field and one target type. Retyping five
columns meant five chained nodes, each with its own field name to keep in step
and its own error setting to remember — and the editor gives no hint that
chaining is what you are supposed to do.

The node now holds a list of conversions. Each row has its own field, target
type, date format, separator, element type and target field, so one node can
send `amount` to Float, `qty` to Integer, `created_at` to Date and `tags` to an
Array of UUIDs. **Add Conversion** adds a row; the bin icon removes one.

**On Error** is now a node-level default that any row may override, which is the
case chaining was really being used for: fail hard on a key column while letting
an optional one go null. A row left on *Use node default* follows the node.

Rows apply in the order shown, and each one reads the message as it arrived
rather than as the row above it left it — so a row's result never depends on
where it sits in the list. Nothing is written until every row has resolved: a row
that fails under *Fail* leaves the message exactly as it came in, instead of
handing a half-converted row to the sink on a workflow set to continue on error.

Existing nodes are unchanged and keep working; the editor shows a stored
single-field conversion as the first row and migrates it on the first edit.

### Fixed — typing a field name in a `set` node scattered it across other rows

A `set` (and `advanced`) node stores its mappings as flat `column.<path>` keys,
so the row order in the editor is nothing but object key order. Renaming rebuilt
that object as `{ ...others, ['column.' + newPath]: value }`, which dropped the
edited key and re-appended it last. The Target Path input fires per keystroke, so
each character sent its row to the bottom of the list — and because rows are
keyed by position, the caret was left in whichever row had moved up into it.
Typing `_id` into the first of three rows produced `alpha_`, `betai`, `gammad`.

- **Renaming now rewrites the key in place**, so nothing moves and the caret
  stays put.
- **Renaming onto a path another row already holds no longer merges the two.**
  A config object can only hold the key once, so the write silently discarded one
  row and its value. The typed text stays on screen, the collision is named, and
  it commits as soon as the path is unique again.
- **"Add Field" no longer overwrites an existing row.** The generated name was
  `new_field_<count>`; delete a middle row and the count points at a name that is
  still taken, so the button appeared to do nothing while replacing that row's
  value. It now picks the first free name.
- Both inputs in a row carry an accessible name, so they are reachable without
  relying on visual order.

### Fixed — a `set` node applied its fields in a different order each message

`Prepare` collected the `column.*` entries by ranging a Go map, which is
randomised per range, and a `set` node applies them one at a time. Two columns
touching the same path — or one whose expression reads what another just wrote —
therefore resolved differently from message to message inside a single run, with
nothing wrong in the config and nothing in the logs. They are now sorted by path,
which also puts a parent path before the child that writes into it. The preview
endpoint's unprepared-config fallback shares the same parser, so a node cannot
resolve one way in the editor and another in the engine.

An `advanced` node evaluated into a map and then ranged *that* map to write the
results out, so fixing the evaluation order alone was not enough. `SetData` nests
a dotted path, so overlapping paths gave two different messages from one node and
one input — measured over 300 runs of a node with `column.a` and `column.a.b`,
266 came out `{"a":{"b":"child"}}` and 34 came out `{"a":"parent"}`. The results
are now written in the order they were evaluated in.

The editor's row order cannot be used for this: the config is stored as JSON,
which has no key order, so it is already gone by the time the engine sees it. A
fixed order is what is available, and it is what makes a pipeline that works in
test work in production.

### Added — `data_conversion` converts to JSON for a `json`/`jsonb` column

An object built in a `set` node, or read from a document source, had no way into
a JSON column outside PostgreSQL: `database/sql` rejects a `map[string]any`
outright, and the PostgreSQL sink's own marshalling only runs where it already
knows the column type. The new **JSON / JSONB** target type renders any value as
JSON text.

Text that already holds a JSON object or array passes through unchanged, so it is
not double-encoded into a JSON string; anything else is encoded, so `"123"` stays
the text `"123"` rather than becoming the number `123` — converting to a number is
what the Integer type is for. Text that *opens* like JSON but does not parse is an
error subject to On Error, rather than being quoted and stored: a truncated
payload is a real failure mode and storing `"{\"a\":1"` as a success is not a
useful answer. It is available per element of an Array conversion too, for a
`jsonb[]` column.

### Fixed — `execute_sql` could do nothing and report success

It has no cache and cannot serve a stale answer — it re-resolves its template
against the current message every call and keeps no state between them — but
both ways it could quietly write nothing were open:

- **A node missing `sourceId` or `queryTemplate` returned the message unchanged
  with a nil error.** On the one transformer that exists to *write* rows, that
  leaves the pipeline green and the table empty. It is now an error naming the
  field at fault.
- **A `{{ }}` token that resolved to nothing was bound as NULL and the statement
  ran.** That is correct for an optional field and indistinguishable from a
  typo, and on a write it means a statement that changes nothing, silently,
  forever. The default is unchanged — NULL is the fail-safe direction — but a
  node can now set `onUnresolved: "fail"` to reject it instead, and the editor
  offers the choice.
- **`affectedRowsField` was unreachable from the editor.** The transformer has
  always written the statement's affected-row count into a message field when
  that option is set, and it is the only signal a write node can give about what
  it did — without it, a node that changed nothing looks exactly like one that
  changed a thousand rows. The panel now offers it.

`execute_sql` still does **not** refuse a CDC source, unlike `db_lookup` and
`batch_sql`. That stays deliberate: their guard is about read load, which applies
whatever table is read, while the risk here depends on whether the *target* table
is in the publication — something the node config cannot know. Writing an audit
row nobody streams is legitimate. The editor already warns and names the loop
risk, which is the right layer for a judgement call.


## [1.6.0] — 2026-09-17

This release is mostly about caches that kept serving an answer which was right
once. One bug shape in three places — a key built from the *template* rather
than from the values it resolves to — meant a `db_lookup` handed the first
message's row to every message after it, an `api_lookup` handed one caller's
response, and one caller's credential, to another, and a batched lookup filtered
every message by the first message's values. Neither lookup's Cache TTL was
honest either: a value with no unit was discarded, leaving a cache that never
expired.

Beside those, SQL templates learn list variables so `IN ({{.ids}})` finally has a
working form, `data_conversion` converts to and from lists and UUIDs, `batch_sql`
sources take query parameters, sharding keeps the rows it was meant to keep
together, and seven list endpoints stop paging without an `ORDER BY` — which
could repeat a row on one page and skip it on the next.


### Changed — a `db_lookup` with no Cache TTL now expires after an hour

It used to never expire. `SetLookupCache` reads a ttl of zero as "no expiry" and
the editor's Cache TTL field is empty by default, so once the cache-key defect
below was fixed a workflow served the *right* row — and then went on serving it
after the row had been edited, for as long as the process lived. An enrichment
lookup that can never observe a change to the table it enriches from is a
snapshot, not a cache.

An hour rather than `api_lookup`'s five minutes: a remote HTTP response is
volatile and the call is somebody else's cost, while a lookup table is usually
slow-moving reference data and the query lands on your own database. The point
is turning "never correct again" into "correct within the hour", not minimising
staleness.

The extra query load is bounded from both sides — the cache holds at most 10000
entries, so a workflow with more distinct keys than that is already re-querying
through eviction, and one with fewer costs at most 10000 re-queries an hour.
**If you were relying on the old behaviour, set a long duration** (`87600h`);
`0` still means "do not cache", and the editor now states all three.

### Fixed — every message got the first message's `db_lookup` row

A `db_lookup` in query mode enriched message one correctly and then handed
message one's row to every message after it, however different its key. The
lookup cache was keyed on the *unresolved* `queryTemplate` and `whereClause`
text, so for a node like

```json
{"mode":"query","targetField":"User",
 "queryTemplate":"SELECT * FROM iam.users WHERE id = {{.UserId}}"}
```

every message in the workflow produced a byte-identical cache key — the
per-message input lives entirely inside the `{{ }}` token, and such a node has
no `keyField`, so the key's one message-derived component was `nil` as well.
An unset `ttl` means the entry never expires, so the first row was served for
the lifetime of the engine.

The key now carries a digest of the values the template actually binds,
produced by the same walk that builds the statement (`sqlutil.TemplateArgs`),
so the two cannot drift. A lookup with no `{{ }}` token keys and costs exactly
what it did before.

This is also why the SQL query builder and the node preview disagreed on the
same variable: the builder runs its query directly and never consults the
lookup cache, so it returned the right row while the pipeline returned the
cached one.

### Fixed — `api_lookup` served one caller's response to another

`api_lookup` resolved its URL and body before keying on them, so it never had
the total key collapse above. Three inputs were applied *after* the key was
built and so never reached it:

- **templated headers** — two tenants sharing an endpoint, distinguished only
  by `{"X-Tenant-Id":"{{.tenant}}"}`, shared one cache entry;
- **the templated credential** — a per-message `{{.userToken}}` returned
  whatever the *first* token had fetched. A cache that ignores who asked is a
  disclosure, not just a staleness bug;
- **`responsePath`** — it decides what is extracted and therefore what is
  stored, so two nodes reading different fields of one endpoint collided.

Because the cache key is also the singleflight key, a concurrent pair of
messages also shared one HTTP request, so the second was answered with the
first's response even on a cold cache.

Headers and credentials are now resolved once, before the key, and folded into
it as a SHA-256 digest — never in the clear, since the lookup cache is an
in-memory map whose keys are walked during eviction. Requests that really are
identical still share an entry. Resolving once also stops the retry loop
re-parsing the header JSON on every attempt.

### Fixed — a batched `db_lookup` filtered every message by the first message's values

`getOrCreateBatcher` built its closure once per node id and then handed the same
one back forever, so whatever the first message supplied was frozen into it:

- **A templated `whereClause` was resolved once.** Every later batch was
  filtered by the first message's values — `tenant = {{ .tenant }}` meant every
  message in the workflow was looked up in the first message's tenant. Batching
  coalesces many messages into one query and a per-message WHERE cannot be
  coalesced, so such a node is no longer batched at all; it takes the
  per-message path, which resolves its templates for the message in hand.
- **The source was frozen too.** Repointing the node at another database, or
  rotating its credentials, left the batching path querying the old one until
  the process restarted — defeating the cache invalidation the registry
  performs on a source edit for exactly this reason. Batchers are now keyed by
  a fingerprint of everything the closure captures, so a reconfigured node gets
  a fresh one. The superseded batcher is dropped rather than closed: closing it
  would make a concurrent `Execute` fail, turning a reconfiguration into failed
  messages.
- **`batchSize` ignored a JSON number.** It was read with an `.(int)` assertion
  and a string fallback, neither of which matches the `float64` that JSON
  decodes to, so a configured size silently fell back to the default of 100.

`db_lookup`'s Cache TTL also gained the parsing `api_lookup` did: a value with
no unit is an error naming the field instead of silently meaning "cache
forever", and an explicit `0` disables the cache. Unlike `api_lookup`, an unset
TTL still means no expiry — a lookup table is routinely static reference data,
and changing that default would add a query per message to every existing
workflow.

### Fixed — `api_lookup`'s silent failures

Everything `db_lookup` was given and `api_lookup` was not:

- **A miss is now a decision.** A call that returned 2xx with nothing at the
  response path, and a node too incomplete to make a request, both returned the
  message unchanged with a nil error — so the sink could not tell an enriched
  message from an un-enriched one. Both now go through the `onMiss` policy
  (`passthrough` / `default` / `fail`), which the API Lookup editor now offers.
  A *failed* request keeps its existing behaviour by default — reported when
  there is no Default Value, substituted when there is — but `fail` now
  overrides a Default Value, so "fill in empty responses, yet still fail the
  message on a 500" is expressible for the first time.
- **Cache TTL is bounded and parsed.** The parse error was discarded, so `5` or
  `300` — what people type into a box labelled Cache TTL — left the zero value
  behind, which `SetLookupCache` reads as *never expires*: the field whose only
  purpose is bounding staleness silently unbounded it. An unparseable value is
  now an error naming the field, an unset TTL means 5 minutes rather than
  forever, and `0` disables the cache, which was previously inexpressible.
- **Malformed `headers` or `queryParams` JSON is reported.** A typo used to
  drop them and send the request anyway — unauthenticated, or unfiltered,
  against a real endpoint, reported nowhere.
- **Max Retries works.** The editor's control is a `NumberInput`, so it saves a
  JSON number, and every reader went through `GetConfigString`, which returns
  `""` for a non-string. A retry count set in the editor produced exactly one
  attempt. Numbers and strings are both accepted now.
- **Requests use `httpclient.DataClient`** rather than `http.DefaultClient`,
  which brings the project's connection pooling and dial timeouts. `DataClient`
  is the right one here: it performs no SSRF check, because an `api_lookup`
  pointed at an internal address is an ordinary thing to configure.

### Fixed — the `router` trace step showed the pipeline's output before the pipeline ran

For a node-graph workflow the engine's router *is* the traversal — the whole
DAG runs inside it — so the `router` trace step captured its payload after the
last node while carrying the timestamp routing began. Message traces order
steps by timestamp and rebuild each step's "before" from the previous step's
"after", so the finished payload appeared between the message arriving and the
source node emitting it, and the source node then looked as though it had
deleted every field the pipeline added. The step now records the message the
router was handed. Its duration still covers the traversal.

### Added — a list variable works in a SQL `IN (...)` clause

`id IN ({{.ids}})` had no working form. Every `{{ }}` token became exactly one
bound parameter, so a list was handed to the driver whole and rejected there:
`database/sql` answers `unsupported type []interface {}, a slice of interface`,
and pgx answers `cannot find encode plan for ... into binary format for uuid
(OID 2950)`. It failed the same way for uuid, integer and text columns, on the
first message, every time.

A token that sits directly in an `IN (...)` list now expands to one placeholder
per element, so `id IN ({{.ids}})` becomes `id IN ($1, $2, $3)` with the elements
bound individually. An empty list binds a single NULL — valid SQL in every
dialect and matching nothing, which is what an empty set means. `IN ()` is a
syntax error everywhere, so there was no other choice available.

The expansion is deliberately confined to `IN` lists. `= ANY({{.ids}})` is the
native PostgreSQL array form and already worked by binding the slice whole;
expanding it would produce `= ANY($1, $2)`, a syntax error. A token inside a
subquery — `IN (SELECT ... WHERE k = {{.k}})` — is left alone for the same
reason. Quoted string literals no longer affect the detection either, so a
stray `'in ('` inside a literal cannot open a list.

One token expands to at most 65535 placeholders — PostgreSQL's wire-protocol
limit, and below it SQL Server's own limit of 2100 — and a longer list fails the
node instead. The element count comes from message data, which nothing upstream
bounds, and each element costs a placeholder in the statement text as well as an
argument in the bind list; without the cap a pathological array is built in the
worker's memory before any server gets the chance to reject it.

One function does this for every SQL template path, so all of them gain it at
once: the `db_lookup` node in query mode, the `execute_sql` node, and the
editor's query preview. It also moved from `pkg/comm/transformer/core` down to
`pkg/infra/sqlutil`, next to the placeholder and identifier-quoting rules it
depends on, so sources and sinks can use it without importing a transformer
package. The old `core.ParameterizeTemplate` name still works.

### Added — `data_conversion` converts to a list, to a UUID, and back

The node accepted `int`, `float`, `bool`, `string` and `date` and rejected
everything else with `unsupported target type`. There was no way to build a list
anywhere in Hermod — not through this node, and not through the expression
evaluator, which has no `split`, no `join` and no array constructor — so the new
`IN` expansion above had nothing to feed it except a list that already arrived
as one.

**Array.** Splits text on a separator (default `,`, elements trimmed), reads a
JSON array as a list when the value looks like one, treats a JSON object as a
single element rather than a list of its fields, passes an existing list
through, and wraps a scalar as a one-element list — a lookup keyed on one id is
the degenerate case of a lookup keyed on several. An **Element Type**
(`string`, `int`, `float`, `bool`, `uuid`) coerces every element; it is needed
whenever the column is typed, because splitting text yields strings and a string
does not match an integer or uuid column.

**UUID.** Validates and normalises to lower-case hyphenated form. Accepts
hyphenated, bare hex, braced and `urn:uuid:` forms, and the raw 16 bytes a uuid
column decodes to. There was no UUID conversion at all before — the evaluator's
`uuid` function *generates* one, which is a different thing.

**Back again.** Converting a list to `string` now joins on the separator.
It used to render Go's `%v` form, so a list became the literal text `[a b c]` —
a value no database or downstream system accepts, and the reason a list could
not be converted back to a scalar at all. Two narrower consequences of the same
fix: a `[]byte` value converts to its text rather than to `[97 98]`, and a
nested map or list inside a joined list renders as JSON rather than as `%v`.

### Added — a `batch_sql` source can define query parameters

`{{.last_value}}` was the only variable a scheduled query understood. Any other
token passed through into the SQL as literal text and failed at the server,
because the query was executed with no arguments at all.

A source now carries a **Query Parameters** JSON object, and every token other
than `{{.last_value}}` is bound from it — including a list, which expands inside
an `IN (...)` list like anywhere else. A batch source has no inbound message, so
this is the only place its variables can come from.

Two failure modes are loud rather than silent. A token with no matching
parameter fails the query and names the token, instead of binding NULL and
returning an empty result set that reads as an empty table. A parameters blob
that will not decode is an error rather than an empty map, which would have
dropped every filter the operator configured while leaving the query running.
The editor flags both before the next cron tick.

`{{.last_value}}` keeps its existing textual substitution: operators write it
inside their own quoting (`id > '{{.last_value}}'`), and binding it would break
every query that does. The scheduled run and the editor's sample preview now
resolve queries through the same function, so a query that previews cleanly runs
the same way on the cron.

### Fixed — `db_lookup` bound a list with `=` on the WHERE-clause path

The `keyColumn` path expanded a list into `IN (...)`; the `whereClause` path did
not. A list value there produced `col = $1` — the wrong operator and an argument
no driver can encode. It now builds an `IN (...)` list, and an empty list
resolves to no match instead of an error.

The same path also recognised only `[]any`, `[]string`, `[]int`, `[]int64` and
`[]float64` as lists, so a list arriving as any other slice kind (`[]int32`, for
one) was bound whole and rejected by the driver. Recognition is now by kind, with
`[]byte` and `json.RawMessage` still treated as the scalar blob and JSON values
they are.

### Added — per-row ordering, end to end

Changes to one row now reach the sink in the order the source produced them,
while different rows still run fully in parallel.

Nothing enforced this before. `processMessage` ran on `max_inflight` (128)
workers pulling from one shared queue with no key affinity, so two changes to
the same row raced and the later one could be written first. Measured, ten
changes to one row arrived at the sink as `010 005 006 007 004 002 001 003 008
009` — for CDC that is an older UPDATE landing after a newer one, and the row
keeps the wrong value. The sink writer's per-key shards did preserve order, but
they sit downstream of the reordering and their only test enqueued straight into
the writer, so the gap was invisible.

A source that knows its row identity now stamps `_hermod_order_key`. For
PostgreSQL that is `schema.table` plus the replica-identity columns, on both the
initial load and the CDC stream, so the backfill row and the first change to it
are ordered against each other at the handover instead of racing. The engine
pins a key to one worker and one sink shard.

Messages with no ordering key — a queue message, a cron tick, a batch row — have
no row order to keep and continue to use the shared queue, so they lose no
throughput to affinity they do not need. A table with no primary key or
`REPLICA IDENTITY NOTHING` cannot identify a row, so its changes carry no key
and are not ordered against each other; set a replica identity if you need that.

Cost, measured with `benchstat` over ten paired runs: -2.1% geomean throughput,
with no individually significant regression at any payload size (64 B, 1 KiB,
16 KiB; p ≥ 0.05 each), and allocations unchanged.

### Fixed — `shard_count` scattered the rows it was meant to keep together

With `shard_count` set and no `shard_key_meta`, the sink writer sharded on the
message ID. A CDC message's ID is its LSN, which is unique per change, so every
change to one row hashed to a different shard: turning sharding on scattered
exactly the messages the shards exist to keep in order, and the per-key ordering
the feature promised was never delivered for the source that needs it most.

`shard_key_meta` now defaults to the row key when sharding is enabled. The
README's claim that sharding "guarantees per-key ordering" has been corrected to
describe what it does and what it costs — sharding splits a sink's queue, so
each shard batches independently.


### Fixed — list pages could repeat a row and skip another

Seven list endpoints paged with `LIMIT`/`OFFSET` over no `ORDER BY` at all, so
the engine was free to return the same row on two pages and another on neither.
There was also nothing to order by: `workflows`, `sources`, `sinks`, `users`,
`vhosts`, `workers` and `plugins` had no `created_at` column. Each gained one —
stamped in storage rather than at the call sites, never rewritten by an `UPDATE`,
and backfilled by `Init` for rows that predate it. Lists sort newest first, with
`id` to break ties.

Searching those lists matched with `LIKE` against the raw column. sqlite and
MySQL fold ASCII case on their own, so this looked correct in development;
**PostgreSQL does not**, so on the driver Hermod actually deploys with, typing
`Order` found nothing named `order ingest`. Both sides are now folded in SQL.

The SQL and mongo backends also searched *different fields*, so which one was
deployed changed what the search box found. Both now read one list from
`internal/storage/search.go`.

### Fixed — Available Fields was empty on a source that had never been sampled

A transformation wired to a fully configured source offered no fields, and
nothing was failing anywhere: the list is derived from the upstream source's
*stored* sample, and that sample was only ever written by Test Connection or the
refresh icon. A source created through the API, restored from a bundle, or saved
from the wizard without pressing Test Connection had no sample at all. The editor
now captures one when a transformation is opened.

Closing that gap surfaced two defects in how the editor already wrote to a
source:

- `storage.UpdateSource` wrote `State` on every update, so a `PUT` body with no
  `state` key overwrote the column with null — resetting a `batch_sql`
  `last_value` watermark or a Postgres CDC cursor as a side effect of an
  unrelated save, surfacing only on the next run as already-delivered rows
  arriving again. Absent or null now keeps the stored cursor; `{}` clears it.
- Storing a sample rewrote the rest of the source along with it.


## [1.5.0] — 2026-09-17

This release is mostly the editor telling the truth. A cluster of surfaces
looked configured and could not work: the Discord and Slack sink forms rendered
no fields at all, Telegram's token was written under one name and read under
another, the "sink in use" warning had nothing to trigger it, "Preview Template"
rendered nothing, the SMTP sink's S3 template tab pointed at keys the form never
wrote, and the Available Fields list stayed empty for every node downstream of a
`batch_sql` source. Beside those, the two email sinks become fully templated —
every panmail field, plus `.Format` and `.In` helpers so a date column can be
formatted where the email uses it — and importing a workflow becomes a wizard
over the bundle's contents rather than a raw-JSON textarea, with export finally
carrying every source the workflow references instead of dropping the ones it
names outside a node's `ref_id`.

**If a `db_lookup` or a `batch_sql` source in your pipelines points at a
database that also has CDC enabled, read the fourth entry before upgrading.**
Both run SQL against a source they only name, neither used to check whether that
source was also serving change data capture, and both now refuse. A `batch_sql`
source whose delegate has CDC on no longer builds, so its workflow will not
start; a `db_lookup` pointing at a CDC source fails every message through that
node. `use_cdc` is opt-out — a source carrying no key at all counts as a CDC
source — so this catches configurations that never set the flag either way. SQL
Server is the documented exception, because its CDC is read back through
ordinary queries. The fix is to turn CDC off on that source, or to register a
second, non-CDC source for the same database and point the node at that.

One smaller upgrade note: a panmail sink that templates `base_url` or `api_key`
now needs an `allowed_hosts` list and will not start without one, because a
templated gateway lets a row decide where a tenant-wide credential is sent. A
panmail sink whose gateway and key are static is unaffected.

### Fixed — nodes downstream of a batch_sql source had no available fields

Opening a `db_lookup` wired to a `batch_sql` source showed an empty Available
Fields list, so there was nothing to pick a key field from.

Available Fields is built in the browser from the upstream source's stored
sample (`useNodeContext`), and a source's sample is captured right after a
successful Test Connection (`useSourceForm.testMutation` → `fetchSample`).
`fetchSample` takes the table to sample from `config.tables`, a key a batch
source does not have — its config carries `source_id`, `cron`,
`incremental_column` and `queries` — so it posted the empty string.
`BatchSQLSource.Sample` built its query as `SELECT * FROM <table> LIMIT 1`,
which with no table is `SELECT * FROM  LIMIT 1`: a syntax error. The sample
request 400'd, no sample was ever stored, and every node downstream of the batch
source offered nothing.

`Sample` now previews the first configured query when no table name is given,
which is also the statement the scheduled run executes, so the columns offered
are the columns the pipeline actually produces. `{{.last_value}}` is substituted
the way `runBatch` substitutes it — the empty string before the first run, which
is what that run sees too — and both paths now decode the query list through one
helper so a preview cannot drift from the run. The query is not wrapped in a
`LIMIT`: the statement is the operator's own and the dialect is the delegate's,
so SQL Server and Oracle would reject the wrapper; one row is read and the rows
closed instead. A caller that does pass a table (the column browser, the
sink-side preview) still gets the table query.

Separately, `validateSourceForSampling` asked a batch_sql config for `query` or
`table` and so reported every configured batch source invalid. That rule is
latent — `SamplePanel` is its only consumer and nothing renders it today — but it
is fixed rather than left to be rediscovered if the panel is wired back up.

### Fixed — editing a source did not reach the rows already cached from it

`db_lookup` caches what it reads, and `SetLookupCache` treats `ttl <= 0` as
"never expires" — which is the default, because the editor's Cache TTL box is
empty until somebody fills it in. Nothing dropped those entries when the source
they came from was edited, so "until something evicts it" meant "for the life of
the process": a corrected connection string, a changed table, a rotated
credential all left the old rows being served.

The CDC rule makes it sharper. Switching `use_cdc` on is precisely the edit that
has to stop a lookup working, and it was the one edit a stale cache would serve
straight past.

`Registry.UpdateSource` now drops the lookup rows cached from that source and
only that source — the rest were read from sources nobody edited, and dropping
them would turn every unrelated edit into a throughput cliff. A failed write
keeps the cache, since the source is still what it was and a storage blip should
not become a cache stampede. The key prefix both sides match on lives in
`hermod.LookupCacheKeyPrefix`, trailing separator included: without it,
invalidating source `cust` would also drop everything cached from `customers`.

### Fixed — the worker registration end-to-end test could never run

`worker_e2e.spec.ts` resolved the binary through cwd-relative candidates
(`.dev/hermod`, `./hermod`). Playwright runs from `ui/`, where those are
`ui/.dev/hermod` and `ui/hermod` — paths that have never existed. The spec
failed with "no hermod binary found" while the binary sat built one directory
up, and `HERMOD_BIN` was set nowhere in the repo or in CI. The candidates are
now anchored to the repo root through the `repoRoot()` helper the port
resolution already used.

### Fixed — queries that borrow a source's database could still land on a CDC one

Two node types run SQL against a source they merely name rather than stream
from: `db_lookup`, once per message, and the `batch_sql` source, which holds no
connection of its own and runs whole queries on a cron against the source in its
`source_id`. Neither belongs on a database already paying for logical
replication — and where a `batch_sql` delegate is also a CDC source node, the
same rows arrive twice, once streamed and once batched.

`db_lookup` had carried that rule since it was written, with two holes. It only
fired when the source had an explicit `use_cdc` key, but the factory that builds
a source reads the flag as opt-out — `useCDC := cfg.Config["use_cdc"] !=
"false"` — so a source with no key runs as a CDC source and passed the check
anyway. And it sat inside one arm of the batching branch, so a node with Batch
Lookups switched on skipped it outright, cached the row it was not allowed to
fetch, and served every later message from that cache. `batch_sql` had no rule
at all.

There is now one definition — `hermod.SourceAllowsDirectQueries` — read by the
factory, the lookup transformer and the registry, so the three cannot drift.
`db_lookup` checks once, ahead of both branches. The registry refuses to build a
`batch_sql` source on a CDC delegate, on both of its constructors. SQL Server
stays the documented exception: its CDC is read back through ordinary queries
against change tables.

Two smaller decisions fell out of it. The lookup's refusal deliberately does not
go through `onMiss` — a misconfigured source is not a lookup that found no row,
and a passthrough policy must not turn it into silence. And a `batch_sql`
delegate that cannot be resolved now fails the source naming that delegate,
rather than being waved through: treating a failed lookup as "no objection"
would let a transient storage error during a restart build the very source the
check exists to refuse.

Both editors apply the same rule from one place (`ui/src/lib/sourceCdc.ts`). A
CDC source is listed but not selectable, labelled with the reason rather than
filtered out, so an absent entry never reads as a missing source. A node or
source already pointing at one keeps the value it was configured with and says
why it will not run.

**Behaviour change:** a query target with no `use_cdc` key is now refused. That
is the reading the rest of Hermod already uses, so such a source was being built
as a CDC source regardless — set `use_cdc` to `false` on it, which is what a
lookup or batch target is meant to be.

Validation knows the rule too. `GET /api/workflows/{id}/validate` and every
save now report a `db_lookup` or `batch_sql` node aimed at a CDC source, as a
warning — an error would turn saving the fix into a 400. That is the only
notice a workflow created through the API or restored from a bundle ever gets,
since it never passes through the editor's pickers.

And switching CDC *on* for a source a running workflow queries is now refused.
`checkActiveWorkflows` guarded only sources held in a source node's `ref_id`,
which is one of the ways a workflow names one: a `db_lookup` holds its source in
the node config, and a `batch_sql` source holds its database in `source_id`. A
source reached only those ways could be edited out from under a running
workflow, and after this release that edit breaks it on the next message.
`storage.WorkflowQueriesSource` answers the reference question in one place.

`execute_sql` is deliberately not blocked, because it is not the same hazard.
It writes — `ExecContext`, with nothing to hand back but a row count — so the
risk is not query load on a replicating database but a **feedback loop**: a
write into a published table produces a change event that comes back round the
pipeline. That is scoped to the table while `use_cdc` is scoped to the source,
so refusing the source would break the ordinary case of writing an audit or
status row nobody streams. Its editor names the real risk and leaves the choice.

### Fixed — a sink set to "Sequential Execution" never acknowledged anything it delivered

A sink node with Sequential Execution switched on writes the message itself, so
it deliberately hands the engine no routing targets. The engine read that empty
list as "this workflow has sinks and resolved none of them" — its data-loss
case — and took the branch that refuses to acknowledge, on every message, of a
workflow that was delivering all of them correctly.

Measured on a 202-row PostgreSQL CDC run: every row reached the destination,
all 202 were counted in `hermod_engine_messages_dropped_no_target_total` (a
metric documented as "any non-zero value is an incident"), an ERROR said the
data had gone nowhere, and the replication slot stopped advancing — 108 KB of
WAL retained and never released, growing for the life of the workflow, with the
whole backlog replayed on the next start. With the flag off, the same run
retained nothing.

A sink that writes inline now says so, and the engine acknowledges it. A sink
whose inline write *failed* still does not, so it is redelivered rather than
lost — and with several inline sinks, one failing keeps the message
unacknowledged even if another succeeded.


### Fixed — an enriched CDC message could reach the sink without its enrichment

What a message serialised to depended on whether anything had read it before the
first write. `SetData` hydrated a lazily-decoded payload differently from
`Data()`/`DataRef()`: on a CDC message it buried the row under a nested `after`
key and left the newly written field at the root, where `Payload()` — which
serialises only `data["after"]` — no longer included it. The same message then
came out four different ways, with `MarshalJSON` nesting it twice as
`after.after`.

`db_lookup` is how this reached a destination. In query mode there is no key
field, so nothing reads the message before the result is written, and the Cache
TTL box is empty by default — where `ttl <= 0` means never expire. The first
message took the query path, which happens to read; every message after it was
served from cache and silently lost its looked-up value. Measured live: 1 of 5
rows carried the enrichment. It is rate-dependent, which is what made it hard to
see — a burst is processed concurrently, races past the cold cache, and looks
fine.

Both paths now hydrate through the same helper, so the shape no longer depends
on access order, and `ToMap`/`MarshalJSON` share one after-image. The same
change stops `SetData` destroying a payload that is not a JSON object: the
unmarshal failed, nothing was stored, and the payload bytes were cleared at the
end of the call, so the first write threw away a plain-text body.


### Fixed — Data Conversion reported success when the field did not exist

A field name that resolved to nothing returned the message unchanged with no
error: a green node, untouched data, and nothing anywhere to say the conversion
had not run. A misspelling is the usual way to get there, and the editor offers
field names from the source's stored Sample, which is known to drift from the
names a live CDC stream carries.

An unresolvable field is now a conversion failure and follows the node's Error
Behaviour like any other — which the editor already defaults to "fail", so the
setting an operator is looking at is now the one that applies. Pipelines where
the field is genuinely optional set "keep" to pass the message through
untouched, or "null" to write an explicit null.


### Fixed — the "sink in use" warning could never appear

The sink form asks which workflows use a sink before letting anyone edit it, and
warns "stop these first" when any of them is running. It asked
`GET /api/sinks/{id}/workflows`, which was never registered: every sink edit
page raised a "Request Failed — Not Found" toast, the list came back empty, and
the warning stayed hidden however many live workflows were writing through the
sink. The source side has had the route all along.

It is registered now, and answers the same shape: the running workflows with a
sink node pointing at that id, filtered by the caller's vhost access. A source
node that happens to carry the same id is not one of them.


### Fixed — the Discord and Slack sink forms were blank, and Telegram's token went nowhere

Both types are offered in the sink picker and both are routed to the chat sink
form, which had a branch for Telegram and `default: return null`. Picking either
one showed an empty step. Nothing stopped the save either — neither type has a
required key in the wizard's gate — so the sink stored empty and failed on its
first message with `not configured: missing webhook_url or token/channel_id`.

They have forms now, asking for what the sink actually reads: a webhook URL on
its own, or a bot token with a channel id, with the either/or said out loud
because the sink accepts both shapes and demands one.

The same form's Telegram branch wrote `bot_token` while the factory read
`token`, so the token typed into it reached the sink as `""` and every message
went to `https://api.telegram.org/bot/sendMessage` — a 404 about a bot nobody
has. The factory reads either name now, preferring the form's.

Two things went with it. The chat form carried a second copy of the SMTP form
that nothing could reach (`SinkForm` maps `smtp` to `SMTPSinkConfig`) and that
had drifted from the one that is reached — deleted. And the silent `default` is
now a visible "no form for this sink type", because rendering nothing is what
hid this for as long as it was hidden: the coverage test derives its type list
from the routing map, so a fourth type pointed at that form fails until it has a
branch.


### Fixed — the template preview rendered against a row nobody has

`SinkForm` declared an `incomingPayload` prop and never destructured it, so the
row the editor had already fetched — the one its field picker is built from —
stopped at the form's own signature and never reached the sink forms inside it.

The SMTP preview now opens on that row when the editor has one, and falls back
to the example row only when it does not. The sample box is still editable, so
the fallback is a starting point rather than the only thing on offer.


### Fixed — "Preview Template" never rendered anything

The button was gated on a prop nothing passed, so it never appeared; the route
behind it, `POST /api/sinks/smtp/preview`, was a handler with a comment where
its body should be, answering 200 and an empty response. Writing an email
template meant activating the workflow and mailing someone to find out whether
it worked.

The endpoint renders through the sink's own `BuildEmail` — the same call the
worker makes, reading the same config through the same factory. A preview with a
renderer of its own agrees with the send right up until the day it matters; this
one cannot disagree, because it is the same code. `Write` is now that call plus
the idempotency claim and the send.

The modal shows the subject, the resolved recipients and the body, rendered in
an iframe when the template is HTML. It renders against an example row so a
fresh template shows an email rather than a page of `<no value>`, and the row
comes back in an editable box so it can be replaced with a real one. A template
that does not parse puts its error next to the template, not in a toast.

**Inline templates only.** A URL or S3 template is fetched by the server and a
preview hands back what came out of it, so previewing one would make anyone who
can edit a sink a reader of any address the worker can reach. The request is
refused with that stated, rather than quietly rendering nothing.


### Fixed — the SMTP sink's S3 template tab was inert

The form writes `template_s3_region`, `template_s3_bucket`, `template_s3_key`,
`template_s3_access_key` and `template_s3_secret_key`; the factory read
`s3_region`, `s3_bucket`, and so on. Every field typed into that tab reached the
sink as an empty `S3Config`, so the sink asked S3 for bucket `""` and key `""`,
and the only symptom was a send failing over a bucket nobody had configured.

The factory reads the form's names now, and still reads the bare ones, because a
bundle imported or a sink posted against them is a config that exists. The tab
also gained the **Endpoint** field the factory has always read and the form
never offered, which is what an S3-compatible store needs to be addressable.

The test that covers it fetches the template from a stand-in for S3 and checks
the path that was asked for, because a test that only checks the mapping cannot
tell whether the sink uses it.


### Added — a date column can be formatted where the email uses it

An SMTP template could print `created_at` and little else: the column reaches a
sink as text, and text has no `.Format`. Anyone who wanted `01 Dec 2026`, or a
row's timestamp in the reader's own zone, had to add a transformation upstream
of the sink to get it.

Values that read as a date or a timestamp are now recognised on the way into the
template and carry the time methods:

```
{{ .created_at.Format "2006-01-02" }}                   2026-12-01
{{ .start_at.In "Asia/Jakarta" }}                       2026-12-01T16:30:00+07:00
{{ .start_at.In (time.LoadLocation "Asia/Jakarta") }}   the same
{{ .created_at.Time.Year }}                             2026
```

alongside a function set — `time.LoadLocation`, `time.Now`, `time.Parse`,
`time.Unix`, `time.UnixMilli`, `time.UTC`, `time.Local`, and `now`, `date`,
`dateInZone`, `toDate`:

```
{{ date "02 Jan 2006" .created_at }}
{{ dateInZone "2006-01-02 15:04" "Asia/Jakarta" .created_at }}
{{ (time.Unix .epoch_seconds).Format "15:04" }}
```

A recognised value is still a string, holding the exact text the row carried, so
`{{.created_at}}`, `eq`, `len`, `slice` and `printf "%s"` render what they
rendered before this change. Recognition is by layout, and only for text that
starts with a `YYYY-MM-DD` date: RFC 3339, the PostgreSQL and MySQL timestamp
forms, Go's own, and a bare date. Anything else — an id that happens to be
digits, `2026-13-45` — is left as it was.

The same column arrives in two shapes, and one template has to read both: the
PostgreSQL CDC path sends every column as text, while a query path hands over
the driver's `time.Time`. A driver time now takes a zone by name as well
(`{{ .start_at.In "Asia/Jakarta" }}` used to be a type error on it and worked
on the text column beside it), it still prints exactly as Go prints a time, and
`Sub`, `Before`, `After` and `Equal` read across the two:
`{{ .ended_at.Sub .started_at }}` no longer cares which path each of them came
from.

The methods travel with the message, so they work in the subject, in each
recipient, in the idempotency key and in an inline body. The functions need
Hermod's own renderer: a body fetched from a URL or from S3 is rendered by
gsmail, which parses with no function map, and a `time.` call there is a parse
error that names the function.

The zone database is compiled into the binary (`time/tzdata`), so
`Asia/Jakarta` resolves on an image that ships no `/usr/share/zoneinfo`.


### Added — every panmail field is a template, and a gateway allowlist to bound the two that matter

The panmail sink rendered seven of its settings as Go templates over the message
— from, to, cc, bcc, subject and the two bodies — and passed the rest through
verbatim. The four it passed through are the ones that decide *where* a message
goes: the gateway url, the api key, the provider id and the stored template id.
All four are now templated, so one sink can serve many tenants and pick the
stored template per row (`{{.kind}}`) instead of needing a sink per case.

In scope for every one of them: `{{.id}}`, `{{.operation}}`, `{{.table}}`,
`{{.schema}}`, `{{.metadata.x}}`, and any field of the row — which wins over the
envelope when the names collide.

The provider id and the template id are refused when they render empty rather
than sent. An empty provider sends from whatever the gateway picks, and an empty
template id used to fall through to the body fallback, so a typo in a field name
mailed the wrong thing to a real person instead of failing.

The gateway url and the api key are a different kind of field, because between
them they decide where a tenant-wide credential is sent — and with them
templated, a row decides it. A row reading
`gateway_url = https://attacker.example/` would hand over the key. So templating
either one now requires `allowed_hosts`, and the sink refuses to start without
it:

```
allowed_hosts = *.mail.example.com, mail.example.com
```

Hosts are matched exactly, or by a single leading `*.` over a domain with at
least two labels — `*.com` is refused, it bounds nothing. A rendered host that
matches no rule is refused before the client is built, and the error names the
host without the key. The UI asks for the list as soon as either field contains
`{{`, and the wizard's Next stays disabled until it is filled in.

Two smaller consequences, both deliberate:

- The client cache is keyed on the rendered gateway and key, which a wildcard
  rule lets the upstream table grow without limit. It is bounded at 32 entries
  and evicted least-recently-used.
- A templated gateway joins the derived idempotency key: the same mail to two
  gateways is two sends, and hashing them alike would suppress the second. A
  *static* gateway is deliberately left out, so keys already in the store keep
  matching — an orphaned claim is a message mailed twice.


### Added — importing a workflow is a wizard, not a textarea

Import was a box to paste JSON into and a button. Whatever the file said was
written verbatim, which is fine for a bundle produced by the same instance and
wrong for every other case: a bundle from staging arrives carrying staging's
hostnames, staging's passwords, staging's encryption key, and ids that may
already name something in production.

**Import JSON** now opens a wizard that reads the file first and shows what is
in it, step by step:

- **Bundle** — paste or upload, with a summary of what was found and the
  export's `missing_refs` spelled out rather than discovered later.
- **Workflow** — its name and the vhost it lands in.
- **Sources** and **Sinks** — every one in the bundle, with its real
  configuration form (the same components the Add Source and Add Sink screens
  use) and a **Test connection** button that works before anything is written.
- **Nodes** — the nodes holding something environment-specific: a `db_lookup` or
  enrichment SQL node's source, an `api_lookup`'s address, an `encrypt` or
  `decrypt` node's key. Each is edited with the editor the canvas would use for
  it, so a lookup's source picker offers this instance's sources too and can be
  repointed at one. A node is listed when its config holds a source reference, a
  credential (decided by key shape, the way `configsecrets` decides on the
  server) or an endpoint — so a connector added next year is covered without
  anyone adding it to a list. Mapping and filter nodes describe a shape, travel
  unchanged, and stay out of the way.
- **Review** — a table of exactly what will be created and what will be
  replaced, then one request.

**Id collisions are now a choice.** When a bundle's source, sink or workflow id
already names something here, the wizard says so, names the record it would
replace, and offers to import it as a separate copy instead. Choosing a copy
generates a new id and repoints every reference to it — a source node's
`ref_id`, a `db_lookup`'s `sourceId`, a `batch_sql`'s `source_id`, the
dead-letter sink. That rewriting is pure and unit-tested against all four
reference sites; missing one would produce a workflow that imports cleanly and
then cannot start.

`sources.name` and `sinks.name` are `NOT NULL UNIQUE`, so a copy cannot keep the
original's name: the wizard suggests the nearest free one, and puts it back if
you change your mind. A name already held by a different record is reported on
the field and blocks the import, instead of surfacing as
`constraint failed: UNIQUE constraint failed: sources.name (2067)`.

### Fixed — an exported workflow did not carry every source it uses, and importing one could overwrite a live connection

Export collected a workflow's dependencies by walking its nodes and taking the
`ref_id` of the ones typed `source` or `sink`. That is not the only way a
workflow names a source. A `db_lookup` node holds one in its config under
`sourceId`, the enrichment SQL node holds one under `sourceId` or `sourceID`,
and a `batch_sql` source delegates its connection to a second source through
`config.source_id`. None of those travelled with the bundle, so an export of an
enriched pipeline described a workflow that started on the destination instance
and then failed every message with `failed to get source for lookup`. The
bundle now collects all of them, following the `batch_sql` hop transitively.

A dependency that could not be read was dropped from the bundle in silence,
which is how an export looked complete and was not. A reference that no longer
exists is now listed in the bundle's `missing_refs` and shown in the export
notification; a *storage failure* while reading one is no longer treated as the
same thing, and fails the export rather than quietly shipping a bundle with a
hole in it.

On the way back in, the source and sink upserts ran as
`_ = h.Storage.CreateSource(...)`. An import whose dependencies all failed to
save still answered `201 Created`, and left a workflow pointing at connections
that were never written — the same swallowed-error shape that was fixed for the
workflow row itself one release ago. Every save now reports its failure, and
dependencies are written before the workflow so a failure stops short of
creating one that cannot run.

Two things in an import were not checked at all:

- **Permissions.** The vhost check only looked at the workflow. The bundle's
  sources and sinks carry their own vhost and are upserted by ID, so an editor
  confined to one vhost could hand in a bundle that overwrote a connection —
  host, credentials and all — belonging to a vhost they cannot even read. Every
  bundled resource is now checked.
- **Runtime state.** A bundle is a description of a workflow, not of a running
  one, but the exported JSON carried the origin's runtime columns and the import
  wrote them straight through. Re-importing over an existing source therefore
  replaced its CDC cursor with a position from another database, silently losing
  or replaying everything in between, and reassigned the workflow to a worker
  that does not exist on this instance. Export no longer writes those columns,
  and import preserves this instance's own.

Also fixed: a workflow name went into the `Content-Disposition` filename raw, so
a name containing a quote produced a malformed header and one containing a slash
proposed a path; and in the import modal, pressing **Import Workflow** straight
after pasting a bundle did nothing. The JSON field reformats itself on blur, and
the export writes the bundle on a single line, so pressing the button blurred the
field, rewrote its value and re-rendered the modal between mousedown and mouseup
— no click event was ever produced and it took a second press.

### Fixed — a `jsonb` column arrived as a string on the CDC path, and vanished when it was TOASTed

A PostgreSQL `jsonb` column had two different shapes depending on how the row
reached the pipeline, and the workflow editor showed you the one that does not
run in production.

The snapshot, polling and `Sample` paths read rows through pgx, whose registered
codec unmarshals `jsonb` into a map — so those messages carried a real nested
object. The live CDC path decodes pgoutput tuples by hand, and pgoutput sends
every column as text, so the same column arrived as a string that happened to
contain JSON. The editor builds its *available fields* list from the source's
stored sample, which comes from the first path. It therefore offered
`meta.addr.city`, and on a running CDC pipeline that path resolved to nothing.
Both paths now produce the object.

The second half is worse and is the reason to read this entry. PostgreSQL stores
a `jsonb` value larger than about 2 KB out of line, and an `UPDATE` that does not
touch such a column does not send it — it marks it *unchanged* instead. That
marker was not a case in the tuple decoder at all, so the column was dropped from
the after-image and a sink writing that image lost the document. Every update to
a row with a document of any size, silently. Where the table is `REPLICA IDENTITY
FULL` the before-image does carry the value and the after-image is now completed
from it. Where it is not — `REPLICA IDENTITY DEFAULT` sends no before-image at
all — nothing in the WAL record holds those bytes, so the column stays out of the
row image rather than being invented, and the message now carries
`unchanged_toast_columns` naming it. **If you stream a table with large `jsonb`
or `text` columns, `ALTER TABLE ... REPLICA IDENTITY FULL` is what makes updates
complete.**

MySQL had the same shape problem on its own `JSON` type, on both the binlog and
the query paths, and is fixed the same way.

Only columns the database itself types as JSON are decoded, never columns that
merely contain it: a `VARCHAR` holding `{"a":1}` is still a string. MariaDB is
therefore unchanged — its `JSON` is an alias for `LONGTEXT` and the driver
reports it as `TEXT`, indistinguishable from any other long text column, so
there is nothing to key on and guessing from content would reshape far more than
it fixed.

**This changes the shape of messages from `json`/`jsonb`/`JSON` columns on the
CDC path.** A transformation or sink template that treated such a column as a
string — parsing it itself, or passing it through as text — now receives an
object. Templates that reached into it with gjson's `@fromstr` modifier keep
working, since that modifier is a no-op on a value that is already an object.


## [1.4.0] — 2026-09-14

The FCM sink is the headline. It could address a device, a topic or a condition
and set a title and body, all of them only from message metadata; everything
else Firebase offers had no representation at all. It is now a full client, with
every field a Go template over the message. Two connectors arrive beside it —
the `panmail` sink, and `metis` as both source and sink for a BPMN workflow
engine — and twelve sink types stop rendering the database form instead of their
own fields, a wizard fallthrough rather than a missing-field bug.

**If you run an `encrypt` or `decrypt` node, read the first entry before
deploying.** A field list that matches nothing on the message now fails that
message instead of forwarding it untouched. That is the intent — a decrypt node
that silently passes ciphertext to a sink is the failure the node exists to
prevent — but a stream where some messages legitimately carry none of the named
fields needs `onMissingField: "skip"` to keep working. A partial match is
unaffected: one field present and another absent is an optional column, not a
misconfiguration.

### Changed — `encrypt` and `decrypt` report a field list that matches nothing

A security node whose configured fields are all absent from the message used to
run, touch nothing, and report success: encrypt forwarded plaintext, decrypt
forwarded ciphertext, and nothing anywhere said so. Both now fail the message
instead, naming the fields asked for and the fields the message actually
carries.

This is the misconfiguration operators hit when a source starts delivering a
body that is not a JSON object — the field list still names the old column while
the body now arrives under `payload`. The node looked healthy and the sink
quietly received ciphertext.

It sits one level above the existing `onError` and `onPlaintext` policies, which
are value-level: both need the value in hand, and neither can see a field that
was never reached.

A **partial** miss is deliberately unaffected. One field present and another
absent is an optional column, not a misconfiguration, and failing it would break
every heterogeneous stream.

**If a stream legitimately carries messages with none of the named fields**, set
`onMissingField` to `skip` to restore the previous behaviour. The editor exposes
it as *When no field matches*, next to the other failure policies.

### Added — the FCM sink is a real Firebase client

The Firebase Cloud Messaging sink could address a device, a topic or a
condition and set a notification title and body, all of them only from message
metadata. Everything else FCM offers — Android channels and collapse keys,
APNs badges and background pushes, Web Push links, analytics labels, dry runs,
topic subscription — had no representation at all, and the editor's form
offered four fields: the credentials and three destination defaults.

It is now a full client. Every destination and notification field is a Go
template over the message, so a device token or a deep link comes from a column
rather than needing a transformer to copy it into metadata first. A token field
that renders a comma-separated list fans out as a multicast. Android, APNs and
Web Push each have their own block, because "high priority" and "expire this
after ten minutes" mean different things on each. `subscribe` and `unsubscribe`
actions turn a device-registration table into an FCM audience, so a topic is
addressable without the pipeline holding a token list of its own.

The data payload gained a choice: the envelope it has always sent (the
formatted row under `payload`), the row's own columns as top-level keys, or
nothing at all for a notification-only push.

### Fixed — six ways the FCM sink misbehaved

- **Two defaults produced a message FCM refuses.** Configuring both a default
  device token and a default topic set `Token`, `Topic` *and* `Condition` on
  every message. FCM accepts exactly one, so every send failed with "exactly
  one of token, topic or condition must be specified". The sink now refuses
  that configuration when it is saved.
- **A blank `fcm_token` was treated as a destination.** The check was for the
  key's presence, not its value, so a transformer copying a nullable column
  produced a message addressed to the empty string instead of falling back to
  the configured default.
- **`Ping` sent a real message.** The connection test called `Send` with a
  made-up token, which cost send quota and, with a token that happened to be
  live, would have notified a real device. It now uses `SendDryRun`, and it
  distinguishes a refusal about the message — which proves the round trip
  worked — from one about the credentials, which is the failure it exists to
  find.
- **An empty credentials field silently used the machine's Google
  credentials.** On any host with `gcloud` logged in, that meant pushing to
  whatever project that account defaulted to. Using ambient credentials is now
  an explicit opt-in that has to name its project.
- **A payload over FCM's 4096-byte limit burned the whole retry budget.** FCM
  refuses an oversized message and it will not be smaller next time. The sink
  now checks before sending and reports it as permanent, with `truncate` and
  `drop` available for workflows that would rather deliver something.
- **The column a push was addressed by travelled inside the push.** A
  registration token is a capability — whoever holds it can push to that
  device. Under the new `fields` data mode every column became a data key, so a
  message addressed by `{{.device_token}}` carried that token back to the
  device it was addressed to, and a multicast, whose field holds *every*
  recipient's token, handed each device the whole list. The columns the
  destination templates read are now withheld from the payload; naming one
  under `data_json` puts it back for anyone who wants it.

Refusals FCM calls permanent — a dead registration token, the wrong project,
an invalid argument — are now wrapped in `ErrPermanent`, and a dead token
arrives as an `UnregisteredTokenError` naming the token so the registration can
be pruned. Batching is available through `NewBatching` but off by default: FCM
has no idempotency key, so retrying a partly-delivered batch notifies the
devices that already received it a second time.

The editor's form covers every key, and a Go test reads the form and fails if
it writes a key the sink does not read, or if the sink reads one no field
writes.

### Fixed — twelve sink types were rendering the database form

Picking **API / Webhook** in the sink wizard showed host, port, database and
table fields. It was not a missing-field bug: `SinkWizard` resolved a type's
form as `configComponents[type] || configComponents['database']`, and twelve
types had no entry in that map, so they silently fell through to the database
form.

For `http` and `websocket` that made the sink unreachable rather than awkward.
The database form never writes a `url`, both types require one, and the wizard
disables Next *and* Save while a requirement is unmet — so there was no way to
create or edit one from any of the four entry points (Add Sink, Edit Sink, the
editor's node modal, the node drawer). Only the REST API could.

All twelve now have a form matched to the keys the factory actually reads:

- **API / Webhook** (`http`) — URL and headers, plus **compression** and
  **timeout**, which `createSinkBase` has always read and which had no input
  anywhere in the UI.
- **WebSocket** — URL, headers, subprotocols, the three timeouts, acknowledgement
  and the four TLS keys `buildWSTLSConfig` reads.
- **MQTT** — broker URL, topic, client id, credentials, QoS, retain, keepalive,
  clean session.
- **File**, **Stdout**, **Event Store**, and the five social sinks
  (Twitter/X, Facebook, Instagram, LinkedIn, TikTok).
- **MongoDB** and **Cassandra** keep the database form, now listed explicitly so
  it is a decision rather than a fall-through.

`MiscSinkConfig.tsx` held the correct `http` form all along but had been
imported by nothing since `ce5d533`; it is deleted. MQTT, File and Event Store
gained requirement gates, because their factory cases return an error rather
than degrading — saving one without them produced a sink that failed only when
it ran.

A test now fails if any type offered in the picker relies on that fall-through.

### Added — panmail sink

A new `panmail` sink sends each message as an email through a
[panmail](https://github.com/gsoultan/panmail) gateway's API, using
`github.com/gsoultan/panmail-sdk`. It sits beside the SMTP sink, which can reach
the same gateway through its SMTP door; what the API buys is the message id every
send returns — the handle delivery events and webhooks are keyed by — and
refusals that say which refusal they are.

Recipients, subject and both bodies are Go templates over the message, as in the
SMTP sink. A stored gateway template can be used instead.

**On retries and duplicate mail.** Sending is not idempotent and the gateway has
no de-duplication key, so a retry after a timeout may deliver a second copy. The
SDK refuses to make that call for you and never repeats a send whose outcome it
does not know; Hermod's `RetrySink` has no such discrimination and retries every
error alike. The sink resolves this with the idempotency claim:

- a refusal the gateway **stated** (rate limit, full backlog, bad key, bad
  argument) means the message was definitively not accepted, so the claim is
  released and a retry is free to take it;
- an **unknown** outcome keeps the claim, so the retry that follows finds the key
  taken and does nothing instead of mailing the recipient again.

With idempotency off there is nothing to hold the claim; the error says that,
rather than looking like any other failure. Turning it on is worth more for this
sink than for most.

The SMTP sink's idempotency-store wiring moved into
`internal/factory/idempotency.go` and is shared, with the sink name as the table
prefix so two sinks over one database cannot suppress each other's sends.

### Added — metis source and sink, for a BPMN workflow engine

Two new connectors reach a [Metis](https://github.com/gsoultan/metis) BPMN 2.0
workflow engine through `github.com/gsoultan/metis-sdk`, a client that depends on
nothing outside the standard library.

The **`metis` sink** turns each message into one act on the engine, chosen by its
`action` setting:

- `start_process` — start an instance of a deployed definition, so a committed
  database transaction is what begins the business process that answers it;
- `send_message` — correlate a message into whichever instance is already waiting
  on it, selected by a correlation key;
- `broadcast_signal` — reach every instance in the project listening for it.

The message's data map becomes the process variables, with the envelope (`id`,
`operation`, `table`, `schema`) written underneath it so a CDC row's own column
named `table` still wins. `variable_fields` narrows that to a named subset. The
definition key, message name, signal name and correlation key are Go templates
over the message.

**On retries and duplicate process instances.** Starting a process is not
idempotent and the engine has no de-duplication key, so this uses the same
idempotency claim as the panmail sink — but draws the line in a different place,
because the engine's failures are not the gateway's:

- a **stated** refusal (400, 401, 403, 404) means the request was rejected before
  anything was written, so the claim is released and a corrected retry may take
  it;
- an **unknown** outcome keeps the claim. That covers a transport failure *and a
  5xx*: a 500 is an answer that says the engine broke, not that it broke before
  committing the instance. Treating it as a refusal is what would start somebody's
  order-fulfilment process twice.

`TestWrite_ServerErrorKeepsTheClaim` fails when that classification is inverted,
so the distinction is verified rather than asserted.

The **`metis` source** polls a project and emits one message per row of a chosen
stream — `instances`, `tasks` or `incidents` — which is how process history
reaches a warehouse. Its listings are newest-first with no "since" filter, so the
source keeps the watermark itself: the `created_at` of the last row the pipeline
**acknowledged**, plus the ids of any rows sharing that exact instant, so a tie
is neither re-delivered nor dropped.

Only `Ack` moves it. Reading moves a second, in-process position that stops a
running poll re-reading what it just handed out, and that one is deliberately not
persisted — advancing the *persisted* cursor on read is the defect this
repository has fixed in ten other polling sources, and
`TestAck_AdvancesTheCursorAndReadDoesNot` fails when it is reintroduced.

The incidents stream carries a limitation the engine's API imposes: incidents are
listed per instance, not per project, so the source finds failed instances first
and asks each one. That is a request per failed instance per poll, and an
instance that fails after ageing out of `scan_pages` of the instance listing is
never asked.

Both connectors refuse plaintext `http` to a non-loopback host, because the
bearer token travels in a header; both take either a token or a username and
password, and prefer the password for a long-running pipeline, since only that
can log in again when the token expires. `Ping` lists projects rather than
writing, so a health check never starts somebody's process. Both are registered
in the `pkg/comm/conformance` contract suite.

`connectorRequirements` gained an optional `when` predicate on a required field,
because the metis sink's required name field follows its action: demanding a
definition key, a message name *and* a signal name at once would disable Next for
every configuration that is actually valid.

## [1.3.0] — 2026-09-11

The trace tables are the headline: listing traces was a sequential scan and
`message_trace_steps` stored every payload twice. Both are fixed, and
`currentSchemaVersion` moves to 2 as a result — **read the upgrade note below
before deploying**, because an older binary is refused rather than left failing
every trace write. The dashboard gains persisted history and panels for latency,
error rate, backpressure and circuit breakers. `db_lookup` gets a correctness
fix that made "Flatten Result" appear to do nothing, and the transformation
preview stops hiding what it did — including a CDC row that could lose its own
`table` or `id` column.

### Changed — message traces: half the disk, and a list that stops scanning the table

Two separate problems, one table. `message_trace_steps` is the largest thing
Hermod writes — a row per node per message — and it was both storing more than
it needed and being read in the worst possible way.

**Listing traces was a sequential scan.** The list query was
`SELECT DISTINCT message_id, MIN(timestamp) ... GROUP BY message_id`, which no
index can satisfy: every step a workflow had ever produced had to be aggregated
before the first 25 rows could come back. Measured on PostgreSQL 17 at 250k
steps — a Seq Scan, ~390 MB of buffer I/O and 58.5 ms to return 25 rows, growing
linearly with the table. A new `message_traces` table holds one row per traced
message, written alongside the steps, so the same page is an index scan:
**0.071 ms, and flat as the table grows.**

**Half the table was storing the payload twice.** `before_data` held what
entered a node, which is by definition the `after_data` of the node before it;
it is reconstructed on read instead. The `id` was a UUID written on every step
and selected by nothing — the same write-only column `dashboard_history` had.
Measured with realistic incompressible payloads, 250k rows: **262 MB → 123 MB.**

Also in this change:

- **Paging is by cursor.** `GET /api/workflows/{id}/traces` accepts `before`
  (RFC3339), so the next page is an index seek rather than a scan-and-discard.
  `limit`/`offset`/`page` still work; the trace viewer now uses the cursor.
- **One step cannot write an unbounded row.** Payloads over
  `HERMOD_TRACE_MAX_PAYLOAD_BYTES` (default 32 KiB) are replaced by a marker
  that is itself valid JSON, so the viewer still renders it.
- **Retention on PostgreSQL drops partitions instead of deleting rows.** New
  PostgreSQL tables are `PARTITION BY RANGE (timestamp)` with a day per
  partition, a DEFAULT partition so a lagging maintenance run can never fail an
  insert, and a week of lookahead so attaching one never waits on a DEFAULT
  scan. Expired days go by `DROP TABLE`: a catalogue change and an unlink, with
  no row-level WAL and the space returned immediately. Opt out with
  `HERMOD_TRACE_PARTITIONING=off`. Existing tables are left alone — a table
  cannot be altered into a partitioned one, and rebuilding one is an operator's
  decision to make in a window, not something to do unattended at start-up.
- **Tracing is off in `DefaultConfig`.** It defaulted to `TraceSampleRate: 1.0`,
  so any engine that did not apply the per-workflow rate traced every message.
  The registry does apply it, which meant the default only governed the paths
  that forgot — the ones nobody is watching. Off is fixable by configuration; a
  full disk is not.

**`currentSchemaVersion` is now 2.** This is the rollback the version exists to
block: the previous release inserts `id` and `before_data` by name and selects
`before_data`, and both columns are gone after this migration. An older binary
would fail every trace write and every trace read, so it is refused instead.

**Upgrading.** The columns are dropped in place where the engine allows it
(PostgreSQL, MySQL). SQLite cannot drop a primary key, so the `id` survives
there and the insert keeps supplying one — no saving on those databases, but no
breakage either. Two things worth doing deliberately:

- If the table is already huge, truncate or copy-and-swap **before** deploying.
  Nothing here bulk-deletes, but the first retention sweep after the parse fix
  above will.
- Traces recorded before this upgrade have no parent row and so will not appear
  in the list until backfilled. This is not run automatically because on a large
  table it is a long aggregate that would block start-up:

  ```sql
  INSERT INTO message_traces (workflow_id, message_id, started_at, last_step_at, duration_ms, step_count, error_count)
  SELECT workflow_id, message_id, MIN(timestamp), MAX(timestamp), COALESCE(SUM(duration_ms),0), COUNT(*),
         COUNT(*) FILTER (WHERE error IS NOT NULL AND error <> '')
  FROM message_trace_steps GROUP BY workflow_id, message_id
  ON CONFLICT DO NOTHING;
  ```

### Fixed — trace retention never ran, and `message_trace_steps` grew without bound

`purgeRetention` parsed each workflow's `trace_retention` and `audit_retention`
with `time.ParseDuration`, which has no `d` unit. The workflow editor defaults
the field to `7d`. So the parse failed **on the default value**, the call site
only acted when the error was nil, and the sweep was skipped — silently, for
every workflow, forever.

Nothing else bounds that table. `message_trace_steps` stores `before_data` and
`after_data`: the entire message payload, twice, per node, per message. The bug
was found on a deployment whose PostgreSQL grew **50 GB in a couple of hours**.

A day-aware `parseDuration` already existed in the same file, 1,400 lines below
the call site. Both call sites now use it, so `7d`, `30d` and `365d` work as the
field has always been documented. An unparseable value is now **logged as an
error** naming the workflow and the value, instead of being swallowed: there is
no safe fallback — defaulting to a short window would delete traces nobody asked
to lose, and defaulting to none restores exactly this bug — so the sweep keeps
the data and says why.

`message_trace_steps` also gained `idx_trace_ts` on `timestamp`. The purge
filters on that column alone and the only existing index was
`(workflow_id, message_id)`, so a sweep that now actually runs would otherwise
sequentially scan the largest table Hermod owns, hourly, once per workflow.
`audit_logs` has had `idx_audit_ts` for this reason all along.

**Upgrading with a table that is already huge:** truncate or copy-and-swap
*before* deploying this. The first successful sweep issues a single
`DELETE ... WHERE timestamp < ?` against everything past the window, which on a
50 GB table means tens of GB of WAL and a table still holding its dead tuples
until `VACUUM FULL`. `CREATE INDEX` on that table will also block startup until
it completes. Both are instant against an empty table.

**Still open — per-workflow trace retention is not per-workflow.**
`PurgeMessageTraces` executes `DELETE FROM message_trace_steps WHERE timestamp
< ?` with no `workflow_id` predicate, but the caller loops over workflows and
computes the cutoff from each one's own setting. A workflow with `7d` therefore
deletes the traces of a workflow configured for `365d`, and the sweep repeats
the same global delete once per workflow every hour. Fixing it needs a decision
about traces belonging to deleted workflows, so it is reported rather than
quietly changed.

### Fixed — the dashboard stopped updating when nothing was happening

The only thing that ever pushed dashboard statistics was `BroadcastStatus`, and
that is wired to an engine's status-change callback. With no workflow running
there is no engine, so nothing fired: the WebSocket delivered one snapshot when
the page loaded and then went silent. Measured against a running server, that
was one message in fifteen seconds — uptime, worker count and health frozen at
whatever they happened to be when the page opened.

This is the worst possible failure for a monitoring screen, because a dashboard
that has stopped updating looks exactly like a system with nothing wrong. The
registry now samples on a five-second tick regardless of engine activity, which
is the floor rather than the only source: `BroadcastStatus` still pushes on
engine activity so a busy pipeline stays responsive.

Two related gaps closed with it. The socket was opened once with no `onclose`
or `onerror`, so a dropped connection was never re-established and never
surfaced; it now reconnects with jittered backoff and the header says plainly
whether what you are reading is **Live** or **Reconnecting**. And every fetch
ended in `.catch(console.error)`, so an API returning 500 rendered as a tidy
dashboard full of zeros — which reads as "healthy and idle". Failures are now
shown.

### Removed — the dashboard's invented trend badge

The throughput card rendered a green "+5%" whenever throughput was above zero.
It was a literal `5` in the source, with no previous value behind it and no
period it referred to. A fabricated number on the one screen whose entire job
is to be believed costs more than the decoration was worth.

### Added — latency, error rate, backpressure and circuit breakers on the dashboard

The engines already computed all of this per workflow and it had nowhere to go:
`telemetry.StatusUpdate` carried average latency, sink buffer fill and per-sink
circuit-breaker state, and the dashboard read throughput and lag from it and
dropped the rest. It is now aggregated across running engines, each with the
combining rule the quantity actually calls for — throughput sums, latency
averages over engines that report one, and backpressure takes the *worst* sink
rather than the mean, because one jammed sink among nine idle ones is a stalled
pipeline and averaging it to 10% is the reading least likely to get anyone to
look.

Error rate is derived from the persisted counters as the dead-lettered share of
everything attempted. There is deliberately no separate dead-letter count:
`total_errors` already is that number, and showing one value twice under two
names is how a dashboard loses the reader's trust.

The page also now shows the six figures the API had been returning all along
and the UI discarded — lag, failed workflows, uptime, and the running-against-
configured counts for sources and sinks.

### Added — persisted dashboard history

The throughput chart lived entirely in React state, so every reload threw the
trend away and restarted from a flat line, making a page refresh
indistinguishable from an outage. Samples are now written to a new
`dashboard_history` table on the same five-second tick and the chart is seeded
from `GET /api/dashboard/history` on load.

The global series is always kept, because history exists to answer questions
asked after the fact and a series that only accrues while someone has the page
open is missing for exactly the outage nobody was watching. Per-tenant series
accrue while that tenant's dashboard is open. The table is swept on the
existing hourly retention pass with a seven-day window, and both the window and
the row limit on the endpoint are clamped, since both come off the query string.

`currentSchemaVersion` is deliberately unchanged. The previous release never
reads or writes `dashboard_history`, nothing existing changed shape, and no
foreign key points at it, so a rollback leaves the table unpopulated rather
than misread — and bumping the version would have refused start-up during
exactly the rollback it was meant to make safe.

**What it costs, and how to spend less.** This is the only append-only table in
the metadata database — a row every five seconds per watched vhost, whether or
not anyone is looking — so its footprint is a feature of the product, not an
implementation detail. Measured in SQLite over one week of one series it is
**14.08 MB**, down from 21 MB as first written:

- the surrogate UUID primary key is gone. Rows here are never addressed
  individually — every read is a range scan over `(vhost, timestamp)` and every
  delete a range sweep — so the id was written on every tick and selected by
  nothing. It was 9.6 MB of a 21 MB table, 46% of the disk, and on MongoDB a
  36-byte random `_id` has been replaced by the driver's 12-byte ascending
  ObjectId;
- timestamps are truncated to the second. A five-second sample never had
  microsecond precision, and the SQLite driver stores a `time.Time` as text, so
  those digits were bytes in the row and again in the covering index.

Two new environment variables make the rest adjustable, because the right
answer depends on the box: `HERMOD_DASHBOARD_SAMPLE_INTERVAL` (default `5s`)
and `HERMOD_DASHBOARD_HISTORY_RETENTION` (default `168h`). They multiply —
`30s` at `24h` is roughly 1/42 of the default footprint. Setting retention to
`0` turns history off entirely and sweeps what is already there: the dashboard
stays live, the chart just shows what the open page has collected. A malformed
value falls back to the default rather than to zero, so a typo cannot silently
delete the series.

Backends that cannot store history — Pebble, and any worker node, which reaches
the control plane over HTTP and owns no database — now say so with
`hermod.ErrNotSupported` instead of a bare error or a silent `nil`. The sampler
latches that and stops asking. Previously Pebble logged a failure every five
seconds forever, which made the backend that stores no history the one that
wrote the most to disk.
### Fixed — `db_lookup` stopped flattening after the first message with a given key

`flattenInto` ("Flatten Result") was applied only on the path that actually
queried the database. Every lookup is cached, and with no Cache TTL configured
it is cached forever, so the second message carrying a given key took the
cache-hit path — which wrote the target field and returned, skipping flattening
entirely. One configuration therefore produced two different message shapes:
message one had the columns as fields, every message after it did not.

The editor made this look like the feature simply did nothing. The live preview
re-runs on a debounce, so by the time an operator turned Flatten Result on and
pressed **Run Preview**, the lookup was already cached and the flattened fields
never appeared.

Both paths now go through one function, so what is written into the message no
longer depends on whether the row came from the database or the cache.

The cache key also interpolated the key value with `%v` alone, so the string
`"1"` and the number `1` hashed to the same entry and two lookups keyed on the
same id in different types served each other's rows. The key now includes the
type.

### Added — the preview panel states what happened to the target field

A lookup that matches no row passes the message through unchanged and without an
error (`onMiss` defaults to passthrough), so a miss and a working lookup rendered
as identical JSON. For a CDC sample the enriched field also lands nested inside
`after`, while every field picker in the editor shows the hoisted root path — so
an operator looking for `user_details` saw `after`.

The panel now reports the node's target field above the JSON: its value when the
field was produced, and **Not produced** with the reason when it was not. The
path is resolved the same way the rest of the editor resolves it, so the panel
and the field pickers agree.

### Added — `db_lookup` lets you choose what a miss does

`onMiss` has been in the transformer since miss policies were introduced, and
its whole purpose is that a lookup finding no row should be an explicit,
auditable choice rather than a silent passthrough. The editor never offered the
choice, so every workflow ran on whichever policy was inferred from whether
Default Value happened to be filled in.

The Advanced tab now has **When no row matches**: pass the message through, write
the default value, or fail the message. It mirrors the backend's inference, so
an unset policy displays the one actually in force rather than a blank field,
and it warns when "write the default value" is selected with no default value —
a combination that writes nothing and behaves exactly like passthrough.

### Added — `db_lookup` names the paths its output will have

Value Column(s), Target Field and Flatten Result combine into four different
output shapes, and nothing said which one the current settings produce. The
Output Mapping tab now spells out the paths the next node can address — a single
value, an object at the target field, every column of the row, or the flattened
per-column paths — instead of a general tip about objects.
### Fixed — a previewed CDC row lost its own `table`, `id` or `operation` column

`populateMessageFromMap` copied the message envelope's system fields into the
data map "for convenience in transformations". `ToMap` serialises a CDC message
by marshalling that same data map as the after-image, so two things followed.

Every system field appeared twice in a previewed message — once at the root,
once inside `after` — which is most of why the preview panel was hard to read.

Worse, the copy raced the after-image. Both write the same key and Go randomises
map iteration order, so a row with a column called `table`, `id`, `operation`,
`op` or `schema` kept the envelope's value instead of its own in roughly three
previews out of four. The operator then mapped downstream nodes against a value
the row does not have. Measured before the fix: 15 of 20 runs lost the column;
after, 20 of 20 keep it.

The copy was never needed. `evaluator.GetMsgValByPath` already exposes
`operation`, `op`, `table`, `schema` and `id` as virtual fields resolved from the
message itself, and deliberately lets a real data column of the same name
outrank them — leaving these out of the data map is what gives that rule
something to resolve against.

Only the preview is affected: a live CDC source sets the after-image as the
payload (`SetAfter`), so `ToMap` never falls back to the data map for it.
Non-CDC samples are untouched, because there is no after-image to duplicate into
and dropping the copy would change the previewed type of a field like `id`.

### Added — detect decryption settings from a sample value

The decrypt node's settings interact: the key format decides the key bytes, the
encoding decides the payload bytes, the nonce length decides where the
ciphertext starts, the tag position decides which end the tag is on, and the AAD
decides whether authentication can succeed at all. One wrong setting is
indistinguishable from all of them wrong, so matching an external system meant
searching that space by hand with nothing to search by. 1.2.0 made every
combination expressible; it did not make the right one findable.

**Detect settings** in the decrypt editor takes one encrypted value and the key
and reports the configurations that actually read it, each with a truncated
preview and an Apply button. `POST /api/transformations/detect-decryption` is
the same thing for scripting.

Confidence is load-bearing rather than decorative. `certain` means an
authenticated algorithm verified its tag, so the configuration is not a guess —
nothing else could have produced that value. `likely` means an unauthenticated
mode produced plausible-looking text, which on a short value can be coincidence,
and the UI says so at the point of applying it. Ranking puts proven candidates
first, and candidates differing only between the base64 and base64url alphabets
are collapsed, since offering a choice that is not a choice is noise.

Two things are deliberately not searched, and the failure reason says so instead
of leaving them to be discovered. PBKDF2 and scrypt take a salt and cost
parameters that are inputs rather than properties of the ciphertext — guessing a
salt is a dictionary attack, not a search. A fixed IV has nothing in the payload
to recover it from.

The endpoint is editor-only and grants no capability its caller lacked: it needs
the key, so anyone able to call it could already decrypt. It never echoes the key
back, sends `Cache-Control: no-store`, and truncates the preview so it cannot be
used to drain a column.

### Fixed — a source payload that was not a JSON object was silently dropped

Sources are free to deliver a bare string, a number, or bytes that are not JSON
at all: a RabbitMQ queue carrying plain text, a Kafka topic of CSV lines, a file
read in `raw` mode. Only JSON *objects* survived. Anything else reached the sink
as `{"id":"…","metadata":{…}}` — the body gone, no error logged, nothing in the
trace. `MarshalJSON` unmarshalled the payload into the output map and discarded
the error, so a payload with no fields to merge simply left nothing behind.

A payload that is not a JSON object is now preserved under a `payload` field,
holding the decoded JSON value where there is one (`42` stays a number, `[1,2]`
stays an array) and the literal text otherwise. It is addressable by
transformations and by sink templates as `{{.payload}}`.

Three consequences of the same root cause are fixed together:

- **Bodies reaching the sink.** Any sink configured with `format: json` or
  `format: cdc` now emits the body. Sinks with no `format` set were never
  affected — they publish `Payload()` bytes directly and always passed strings
  through untouched.
- **The workflow editor and message traces.** `ToMap` carried the same ignored
  error, so a string payload rendered as an empty body in the test/preview panel
  and in traces. It now agrees with `MarshalJSON`, and a test pins them together.
- **CDC messages whose payload was not JSON.** These failed to marshal at all
  (`invalid character 'h' looking for beginning of value`), failing the sink
  write rather than losing the body quietly. The `before`/`after` envelope now
  wraps such bytes instead of rejecting them.

The S3 Parquet sink needed a matching change. It refused a record it could not
build a row from by testing `Data()` for emptiness, which is exactly the
invariant that moved: a non-object payload now decodes to one synthetic field,
so the check passed the record through to the writer and the batch failed in
`WriteStop` with `interface conversion: interface {} is nil, not string` --
naming neither the record nor the reason. The guard now measures a record
against the schema's own columns, which is what it always meant.

The fix is in the message layer, so every source benefits without connector
changes. JSON object payloads serialise exactly as before. Array payloads were
already exposed under `payload`, which is why that name was widened to cover
strings and scalars rather than a new one introduced: existing `{{.payload}}`
templates keep resolving. Arrays also gain determinism — whether an array
survived used to depend on whether a transformation had read the message first.

## [1.2.0] — 2026-09-10

The `encrypt` and `decrypt` transformations added in 1.1.0 gain an algorithm
picker, and `decrypt` stops silently doing nothing on data Hermod did not write.
`enc:v1:` values written by 1.1.0 keep decrypting unchanged under the default
configuration; a regression test pins that literal wire format.

Nothing in the public Go API changed and no dependency moved, so this carries no
security fix of its own — but the bug it fixes is a security-relevant one: a
decrypt node pointed at data another system encrypted reported success while
forwarding ciphertext to the sink. If you run one, check that it is actually
decrypting rather than passing values through.

### Fixed — `decrypt` silently did nothing on data Hermod had not encrypted

In 1.1.0 the node only touched values carrying its own `enc:v1:` prefix and
passed everything else through. That is right midway through a rollout, when a
column holds a mix of sealed and plain values — and it meant that pointing the
node at a column encrypted by *another* application matched nothing, changed
nothing, and reported success, with no error and nothing in the logs. The
pipeline looked healthy while forwarding ciphertext to the destination, which is
the same class of failure as an unknown transformation type resolving to a no-op.

Setting `format` to `raw` now drops the envelope: every listed field is
decrypted, and a value that will not decrypt is an error rather than a
pass-through. Together with `ivPlacement`, `encoding` and the key formats below,
that is enough to describe what an external system actually wrote — verified in
both directions against `openssl enc -aes-256-cbc`. For operators staying on the
envelope format, the new `onPlaintext` policy (`passthrough`, the default,
`fail`, or `null`) turns the silence into a stopped pipeline once a rollout is
complete.

### Added — an algorithm, key-derivation and encoding picker

- **Fourteen algorithms.** AES-128/192/256 in GCM, CBC, CTR and CFB, plus
  ChaCha20-Poly1305 and XChaCha20-Poly1305. AES-256-GCM stays the default. GCM
  and Poly1305 are authenticated and detect a modified ciphertext; CBC, CTR and
  CFB cannot, and are offered so that data another system already wrote in them
  can be read at all. The editor says which is which at the point of choosing,
  and a Go test fails the build if the two lists ever drift apart.
- **Key derivation is selectable.** `passphrase` (SHA-256 of the text — 1.1.0's
  behaviour, and still the default), `raw`, `hex` and `base64` for key material
  of exactly the algorithm's length, and `pbkdf2` or `scrypt` for a human-chosen
  password. A raw key of the wrong length is an error rather than padded or
  truncated: padding leaves the remaining bytes known to an attacker, and
  truncating means two keys sharing a prefix encrypt identically, so an operator
  rotating between them would see success and get no rotation. PBKDF2 and scrypt
  require a salt and have no default for it.
- **Payload encoding is selectable** — `base64`, `base64url` or `hex` — and
  decoding accepts either base64 alphabet with or without padding, because
  external systems disagree about both and the difference otherwise looks
  exactly like a wrong key.
- **`enc:v2:` names its algorithm.** A value can then be read without the node
  being told how it was written, and a node explicitly configured for a
  different algorithm reports the conflict instead of failing with a generic
  authentication error. A node configured the way 1.1.0 behaved still emits
  `enc:v1:`, so a mixed-version fleet keeps working during a rollout.
- **Optional `aad`** binds additional authenticated data to the ciphertext for
  the GCM and Poly1305 modes. It is rejected for the unauthenticated modes
  rather than accepted and dropped, which would suggest a binding that does not
  exist.

Three limits are worth knowing before leaving the defaults. In `raw` format
nothing marks a value as encrypted, so encrypting into it is not idempotent —
running the same workflow twice encrypts the column twice. The optional fixed IV
exists only to match external systems that use one: it makes identical inputs
produce identical ciphertext, and under GCM or CTR reusing an IV with one key
exposes the XOR of the two plaintexts and, for GCM, the authentication key. And
CBC, CTR and CFB cannot detect tampering at all — a wrong key yields plausible
garbage rather than an error, except where CBC's padding check happens to catch
it.

### Added — decrypted JSON can become an object

A column often holds one JSON document rather than a scalar, and decrypting it
returned a *string* that happened to contain JSON. That is not the same as an
object: no downstream node could address into it with a dotted path, and the live
preview rendered it as a single escaped line instead of a tree.

`decrypt` now takes **`parseJson`** — `off` (the default), `objects`, or
`strict`. `objects` parses a value that starts with `{` or `[` and leaves
everything else as text; `strict` treats the whole value as a JSON document,
scalars included, and routes a parse failure through the existing `onError`
policy. Parsing is opt-in because it changes a field's type, and doing that
silently would reshape every message flowing through an existing node.

The split between the two modes is deliberate. A decrypted `"12345"` is valid
JSON, so a single "parse if you can" mode would quietly turn an account number
into a float — a schema change downstream that nobody asked for. `objects` never
does that; `strict` is how an operator asks for it, and is also what complains
when a column declared to be JSON is not.

`encrypt` gained the inverse, **`serializeJson`**. It previously refused a field
holding an object, because rendering a map with `%v` produces Go syntax that
decrypt would hand back as a literal string. With the opt-in the subtree is
marshalled and sealed as one document, so an object survives a full round trip
and a later node can mask or map `payload.contact.email` directly. Without it the
refusal stands, and the error now names the option that lifts it.


### Added — an explicit AAD mode, and a diagnosis for authentication failures

An authenticated algorithm reports a wrong key, a wrong AAD and a tampered
ciphertext identically. That is correct — GCM cannot distinguish them — and it
means one opaque error covers every setting on the node. Configuring a decrypt
node against a system you do not control turns into guesswork, and the guess
people reach for first is "the key must be wrong", which it usually is not.

`diagnose` on the decrypt node decrypts once **without** checking the tag and
reports which half is wrong: either the key and framing are right and the AAD is
the difference, or the trial produced nothing sensible and the AAD is not worth
looking at. The trial result is never returned or logged — only the
classification — because handing back unauthenticated plaintext is exactly what
the tag exists to prevent. It is off by default, both for that reason and
because reporting whether forged input decrypts to something plausible is a
small oracle to expose on a hot path. The check reads "plausible" as well-formed
text, so a binary plaintext reads as "key wrong" even when the key is right; the
message says so rather than overstating what it knows.

Alongside it, **`aadMode`** makes the AAD an explicit choice — `none` (the
default), `value`, or `key` — instead of inferring it from whether a text box is
empty. An empty box could equally mean "no AAD" or "not filled in yet", and the
two produce ciphertext that cannot be told apart until it fails to open;
selecting `none` now also genuinely drops a value left behind in the field
rather than leaving it quietly in effect. Nodes that set only `aad`, from before
the mode existed, keep working unchanged.

`aadMode: "key"` covers systems that pass the encryption key itself as the AAD.
It buys nothing — the key is already bound to the ciphertext by construction —
but it is what their data requires, and without the preset there is nothing to
discover it from, because the failure is identical to a wrong key.


### Added — tag placement and nonce length for AES-GCM

The last two ways an external AES-GCM value can be framed differently from Go's.
`gcm.Seal` appends the authentication tag, so a Go-written value is
nonce||ciphertext||tag with a 12-byte nonce. Node's crypto, Java's Cipher and
.NET's AesGcm all return the tag *separately*, which leaves whoever wrote the
storage code to choose where it goes — and putting it in front of the ciphertext
is a common choice. 16-byte nonces appear for the same reason: nothing stopped
them.

Neither is recoverable from the bytes. Both layouts are the same length and both
fail authentication in the same way, so `tagPlacement` (`suffix`, the default,
or `prefix`) and `nonceSize` have to be told rather than inferred. Both work for
writing as well as reading, so a pipeline can produce data a partner system
consumes instead of only consuming theirs.

`nonceSize` is GCM-only: the Poly1305 constructions fix their nonce as part of
the construction and the block modes take a full 16-byte IV, so setting it there
is rejected rather than silently ignored. It is also read by presence rather
than by value — an explicit `nonceSize: 0` is a configuration error, and a
sentinel of 0 would have quietly accepted it as "unset". The nonce length is
part of the derived-cipher cache key, because it changes the constructed AEAD
and two nodes sharing a passphrase must not share an entry across it.

Fixtures for both come from Node's crypto module rather than from this package,
so they test interoperability instead of self-consistency.


## [1.1.0] — 2026-09-09

One new capability and a set of connector-wizard fixes. Nothing in the public Go
API changed, and no dependency moved, so this carries no security fix of its own.

### Added — field-level encryption and decryption

Two transformations, `encrypt` and `decrypt`, seal and unseal named fields with
AES-256-GCM. The configured key is hashed to 256 bits, so any length works, and
encrypt and decrypt nodes must be given the same one.

Three decisions are worth stating, because each one closes a failure that the
obvious implementation leaves open:

- **Ciphertext is tagged `enc:v1:`.** Without a marker the two transformations
  cannot tell ciphertext from plaintext. Re-running a workflow would encrypt an
  already-encrypted column a second time, and decrypt could not distinguish
  "never encrypted" from "corrupt". With it, encrypt skips sealed values and
  decrypt passes untagged ones through — which is also what a column holds
  midway through a rollout. The version segment leaves room for a second scheme
  that does not strand data written under this one.
- **Every value gets a fresh random nonce.** Identical plaintexts therefore
  encrypt differently, which is the safe default and the reason an encrypted
  field cannot be used as a join or lookup key downstream.
- **Both fail closed.** A missing key or an empty field list is an error rather
  than a silent pass-through: a step asked to encrypt that quietly forwards
  plaintext is the whole failure. Decryption failures — a wrong key or an
  altered ciphertext, which GCM reports identically — fail the message by
  default; `onError` can relax that to `skip` or `null`.

There is deliberately no `*` wildcard. Mask has one, but masking every field
degrades a message where encrypting every field destroys it, keys and routing
columns included. Only scalar values can be encrypted: rendering a map with `%v`
gives Go syntax, and decrypt would hand that literal string back in place of the
object, so a field naming an object is refused rather than silently mangled.

Two operational limits worth knowing. The nonce is 96 random bits, and NIST
SP 800-38D caps a key used that way at 2^32 encryptions — reachable on a busy
pipeline, and rotation is what resets it. Values are read through the same JSON
path every other node uses, so a `[]byte` field is already its base64 form by
the time it is encrypted, and round-trips as base64.

The key is set on the node, so it is stored with the workflow definition and is
readable by anyone who can read or export that workflow. Rotating it does not
re-encrypt data already written under the old key.

### Fixed — connector wizards could not be completed

The connection step's **Next** button read config keys that nothing produced.
For a `rabbitmq_queue` source the gate required `url` and `queue`, while the
form writes `host`, `port`, `username`, `password`, `dbname` and `queue_name`
and hides the URL input once a host is set. Neither key was reachable, so the
button was dead for every RabbitMQ queue source and sink.

Test Connection succeeded at the same moment, which is what made it baffling:
`BuildConnectionString` assembles the AMQP URL from the host fields and the
factory reads `queue_name` separately, so the step genuinely worked while the
gate that guarded it asked for fields the user could not fill.

Two connectors had drifted the same way. `mqtt` required `broker` where the form
writes `broker_url`, giving the same dead button; it now also requires a topic,
because the source refuses to start without one. The `snowflake` sink required
`dsn` where both the form and the factory use `connection_string`, so its
"Required:" message named a field the form does not show.

Requirements gained an alias list, so "a server" is one requirement satisfied by
a host *or* a whole connection string, mirroring `BuildConnectionString`'s own
precedence instead of keeping a second copy of it that can drift.

Two further gaps in the same area closed with it:

- **A pasted connection string satisfied every requirement, not just the ones it
  replaces.** Any `uri` or `connection_string` cleared the whole step, so a
  MongoDB source with a URI but no database or collection advanced and failed
  later — at a screen that no longer showed the fields, which is the failure the
  gate exists to prevent. A pasted string now satisfies the host-shaped fields
  only; the factory reads database and collection from their own keys and cannot
  derive either.
- **A connection URL could override the host fields while invisible.**
  `BuildConnectionString` prefers `url` over host and port, but the RabbitMQ
  forms rendered that input only while the host was empty. A URL entered first
  kept winning from behind a field that had disappeared, so editing the host
  changed nothing and Test Connection reported on whichever server the hidden
  URL named. It now stays on screen whenever it holds a value, and its label
  says that it overrides.

### Fixed — palette categories could render under the wrong heading

Category titles are unique only within a group: "Databases", "Messaging &
Streams" and "Social Media" each name both a source and a sink group. The
palette's combined tab keyed one list by title, so three pairs collided and
React warned twelve times per render of the workflow panel. Duplicate keys let
React reuse or drop the wrong child, meaning a category's contents could appear
under another category's heading. Keys now pair the group with the title.

## [1.0.0] — 2026-09-07

The first generally available release. It is `1.0.0-rc.2` plus one concurrency
fix; no dependency changed, so it carries no security fix of its own and
`1.0.0-rc.1`'s advisory remains the current one.

### Fixed — a health pass could clear a stall it raced

`checkHealth` publishes `"running"` whenever the source is up and every sink
answers `Ping`, and a wedged sink does answer `Ping`: it accepts the connection
and never completes a write. So the stall watchdog and the health pass both
write the engine status, and the watchdog has to win.

An earlier fix guarded the write with `engStatus != "stalled"`, which closed the
case of a health tick arriving *after* a stall. It could not close the case
inside a single tick: `engStatus` came from an earlier `GetStatus`, and the
write was a separate lock acquisition, so a watchdog setting `"stalled"` between
the two was overwritten by a guard that had already decided the pipeline was
fine. A supervisor was told the workflow had stalled while the status the UI
reads said it was healthy.

The exclusion moved into the write. `StatusTracker.SetEngineStatusUnless`
decides and publishes under one lock and reports whether it wrote.

The window was only as wide as the gap between the two calls, so it never
reproduced on a developer machine and surfaced instead as an intermittent CI
failure. Both halves of the fix now have a test that fails without it: the
tracker races 2000 pairs of writers, and the engine-level test races the
watchdog against `checkHealth` 300 times.

### The version number, and what it does not buy you

`1.0.0` is the release you can run: the container image, the Helm chart, the
binaries and the git tag were all free at this number.

It is **not** installable with `go get`, and no future release can make it so.
`proxy.golang.org` is immutable and permanently maps `v1.0.0` to the February
commit that carried that tag, under `module github.com/user/hermod` — a path
matching no repository. That is unchanged from
[`go get` does not work at this version, by choice](#go-get-does-not-work-at-this-version-by-choice),
and the `retract` block in `go.mod` deliberately still covers `v1.0.0`:
narrowing it would un-retract the February commit without making this one
reachable, and would break the plain `go get` that currently resolves cleanly to
the newest candidate.

Consume this release as an image, a chart or a binary.

### Known gaps

Everything listed under Known gaps in `1.0.0-rc.1` still applies; none of it was
addressed here. The five social connectors that advance their cursor on read —
Twitter/X, LinkedIn, Facebook, Instagram and TikTok — remain the most
significant: treat a restart as potentially lossy for those.

## [1.0.0-rc.2] — 2026-09-07

The second release candidate. Almost all of it is the editor UI: a measured pass
over rendering, navigation and forms, plus the first-run defect that made a
fresh install unable to start a workflow without a restart. No dependency
changed, so nothing here carries a security fix; `1.0.0-rc.1`'s advisory
remains the current one.

### Fixed — a fresh install could not run anything until you restarted it

A first run has no database, so `shouldStartWorker`
(`cmd/hermod/worker_util.go`) was false at process start and `main` built no
worker. Setup then opened the database the admin chose but left the registry
holding `nil`, so every toggle failed with `registry storage is not
initialized`, with nothing on screen to say a restart was needed. Every
`dev.sh --reset` stack and CI's E2E job ran in that state.

Setup now announces the database it opened and `main` answers by starting a
worker — last, after every setup step has succeeded, and behind a `sync.Once`
so a second call cannot put two workers on the same workflows.

Two data races surfaced alongside it, both on state that is now swapped while
the process runs. `Registry.SetStorage` took `r.mu`, but 57 of the 70 reads of
`r.storage`/`r.logStorage` took nothing, on request paths and on the stats and
retention tickers. `r.mu` could not be the fix — `StartWorkflow` holds it and
calls `ValidateWorkflow`, which reads storage, and `sync.RWMutex` is not
reentrant — so the two fields moved to their own `storeMu` behind `store()` and
`logStore()`. `Handler.Worker` gained the same treatment.

### Fixed — the editor did work on every keystroke and every render

- **Preview ran once a second while idle.** `usePreviewTransformation` spread a
  mutation result into a fresh object each render, so the effect debouncing it
  re-armed its timer every render and the 1s debounce behaved as a 1s poll.
  Measured at 4 requests in 5.6s with no user input.
- **Column discovery queried the sink's own database on every keystroke of a
  table name.** The `mappings.length === 0` guard only closes once a discovery
  succeeds, and a partial table name is not a table, so typing `orders` issued
  six live queries.
- **Raw-JSON panes discarded what you were typing.** They were controlled off
  the node config, so half-typed JSON failed to parse, committed nothing, said
  nothing, and the next unrelated re-render replaced the text with the last
  serialised config. A keystroke that did parse came back reformatted, moving
  the caret to the end.
- **Lists blanked between keystrokes.** No query set `placeholderData` and only
  `WorkflowDetailPage` debounced, so each character minted a query key, data
  dropped to `undefined`, and the table emptied and refilled. Logs did this
  while polling every 5s. Now debounced at 300ms with the previous result held,
  across Workflows, Sources, Sinks, Users, Logs and Audit Logs.
- **`FlowCanvas` merged edges with `JSON.parse(JSON.stringify(...))`.** It read
  as a deep-equality guard and did the opposite: a new object per edge per
  change, so React Flow's memoisation never held and every edge re-rendered
  whenever any one did — several times a second under live telemetry. It also
  silently mangled anything JSON cannot carry.
- **`SinkForm` fetched workers with a bare `useEffect`** — no cache, no dedupe,
  no abort, a request per mount, and a `setState` after unmount if the form
  closed mid-flight. `SourceForm` already read the same list through React
  Query, so one resource had two mechanisms.
- **Seven transformation types rendered their configuration twice.** Config
  moved to a registry but the inline blocks it replaced were never deleted, so
  set, advanced, pipeline, lua, wasm, foreach and aggregate showed their
  settings under both Configuration and Advanced, with stale labels the second
  time. 288 inline lines removed.
- **Forms hydrated over your edits.** `useSourceForm` re-parsed `initialData`
  on every keystroke, restoring a sample `updateConfig` had just cleared;
  `UserForm` and `VHostForm` re-hydrated on every `initialData` identity, so a
  refetch after their own save overwrote in-progress edits.
- Routing nodes previewed the `{branch, result}` envelope instead of the
  message, and `WorkflowsPage` crashed on a non-array `/api/workspaces`
  response.

### Changed — navigation, first paint and layout

- **Cold loads no longer flash white.** The app renders dark by default but the
  theme was applied only after hydration, and `index.html` set no background.
  It now inlines Mantine's own `ColorSchemeScript` algorithm, a `color-scheme`
  meta and matching `theme-color`, and `#root` holds a shell placeholder. First
  paint measured at `rgb(26,27,30)`.
- **Navigation stopped paying a fixed cost.** Router `defaultPreload: 'intent'`
  warms a route's lazy chunk on hover instead of fetching chunk then data in
  series; `defaultPendingMinMs` drops 500 → 0 and `defaultPendingMs` rises
  0 → 300, so a warm route that paints in 20ms no longer costs a pinned 500ms
  full-viewport spinner.
- **The manual chunk buckets are gone**, measured rather than assumed. The
  `reactflow` rule matched a package renamed to `@xyflow/react` long ago, so it
  only ever caught dagre and d3 — and fixing the name made it worse, promoting
  the graph library and drag-and-drop kit onto the login screen's critical path
  at 1.45MB. Rolldown's own splitting tracks the eager/lazy boundary properly.
- **One width grammar for every form.** A measured audit found five different
  grammars across six forms. `<Group grow>` was the broken one — a flex row
  that never wraps, squeezing host/port/user/password to ~80px on a narrow
  viewport instead of stacking. 72 of these became `FormRow`, a `SimpleGrid`
  that does collapse and bottom-aligns, replacing a global `min-height: 1.2em`
  that only ever reserved one line.
- The editor toolbar at 390px was a non-wrapping flex row; it wraps now.
- Two theme blocks were silently dead: Mantine `styles` become inline styles,
  so nested selectors in them were not CSS rules — React rejected them and
  logged an error every render. Active nav links rendered at weight 400 instead
  of 600 and table headers had no background in either scheme.

### Added

- **Search in the workflow palette.** It lists well over a hundred sources,
  sinks and transformations across three tabs and a dozen categories, and the
  only way to find one was to scroll. Labels, sub-types and descriptions are
  all searched — so "drop records" finds Filter — ignoring spaces, underscores
  and slashes, because the catalogue is not consistent about them. A tabbed
  palette hides matches by design, so an empty tab reports where they are, and
  says so rather than offering a link when the target tab is locked.
- **The PWA is finished**: an explicit manifest `id` (it was derived from
  `start_url`, so changing that later would have orphaned every install),
  192/512 PNG icons, a maskable icon inside the inner 80% safe zone, and an
  `apple-touch-icon`, which iOS needs because it ignores the manifest for Add
  to Home Screen.
- **Accessible names that describe the right action.** A bulk find-and-replace
  had given icon buttons the wrong ones: copy-to-clipboard announced "Confirm",
  generate-password announced "Refresh", clear-stream announced "Delete", and
  ten delete buttons in a table all announced "Delete" with nothing to say
  which row. 26 corrected.
- **A bundle budget in CI.** `check-bundle-budget.mjs` sums every script and
  stylesheet `index.html` references and fails past 781kB; measured 736kB. One
  eager import of a page-only library puts it back to the 1,092kB it was before
  the buckets came out, with nothing else in CI noticing.
- Editor measurement scripts (`measure-editor.mjs`, `profile-editor-cpu.mjs`,
  `visual-sweep.mjs`) used to settle the memory and worker-offload questions
  rather than argue them. The apparent +17MB peak on the new code was GC sample
  timing: 4.55 vs 4.35MB sampled over 30s, identical composition.

### Developer experience

- `scripts/dev.sh` chooses its ports rather than assuming they are free. It
  prefers 4005 (API), 50051 (gRPC) and 5175 (UI) and steps up when one is
  taken, so a second stack no longer fails with `address already in use`. The
  gRPC port was previously unmanaged, and a failed bind on it is fatal for the
  whole process.

### Known gaps

- Everything listed under Known gaps in `1.0.0-rc.1` still applies; none of it
  was addressed here.
- The 239kB stylesheet costs 36.8kB over the wire with FCP at 44ms on the
  production build. Splitting it was measured and judged not worth the work,
  and is recorded rather than done.

## [1.0.0-rc.1] — 2026-09-03

A release candidate, not a final release. Everything below is tested and the
gates are green, but most of it landed within the last few weeks and none of it
has yet run in a production deployment. `1.0.0` follows once it has.

### Security

- **`golang.org/x/crypto` 0.54.0 → 0.56.0**, for [GO-2026-6354] and
  [GO-2026-6355] — two denial-of-service defects in `golang.org/x/crypto/ssh`
  where a channel can deadlock on an established connection. Both are reachable
  from the SFTP file source, at `pkg/comm/source/file/generic.go:736`, where
  `sshDialContext` calls `ssh.NewClientConn`.

  The connection is outbound, so reaching it means Hermod has been configured to
  poll an SFTP server that is hostile or has been compromised — not an exposure
  anyone can reach unprompted. It is still reachable, which is why this is an
  upgrade rather than an exemption.

  The handshake was already bounded by a deadline, cleared immediately
  afterwards so transfers are not cut short. That is exactly the window these
  advisories describe, so the timeout does not mitigate them.

  `golang.org/x/text` (0.40.0 → 0.41.0) and three indirect `golang.org/x`
  modules moved with it.

[GO-2026-6354]: https://pkg.go.dev/vuln/GO-2026-6354
[GO-2026-6355]: https://pkg.go.dev/vuln/GO-2026-6355

### The releases before this one are gone

Every earlier release has been deleted: 52 GitHub releases, all 55 tags, and
both GHCR packages (`hermod` and `charts/hermod`). Nothing published under a
`1.x` number before 2026-09-03 is available any more, and none of it should be
treated as a supported upgrade path to this release.

**Container images and charts are gone.** `ghcr.io/gsoultan/hermod:1.7.3`,
`:latest`, and the matching `charts/hermod` versions no longer resolve. If you
are running one, keep your local copy until you have moved to `1.0.0-rc.1`; it
cannot be pulled again.

### `go get` does not work at this version, by choice

The version numbering restarts here, and that is possible everywhere except one
place: `proxy.golang.org` is immutable, and it still maps `v1.0.0` to the commit
that carried that tag in February, under the old `module github.com/user/hermod`
which matched no repository.

```
$ curl proxy.golang.org/github.com/gsoultan/hermod/@v/v1.0.0.info
{"Version":"v1.0.0","Time":"2026-02-09T07:38:40Z","Hash":"915f5346..."}
$ curl proxy.golang.org/github.com/gsoultan/hermod/@v/v1.0.0.mod
module github.com/user/hermod
```

Re-tagging does not change what the proxy serves. Every number from `v1.0.0` to
`v1.7.4` is spent for this module path, and `v1.0.0` has to stay retracted — if
it did not, `go get` would resolve to that February commit and fail on the
module path anyway.

The consequence, stated plainly: **Hermod is not currently consumable as a Go
module.** `go get github.com/gsoultan/hermod` and
`go install github.com/gsoultan/hermod/cmd/hermod@…` do not work at `1.0.0`, and
will not until the line passes `v1.7.4`. The container image, Helm chart,
GitHub release and packaged binaries are unaffected and are the supported ways
to run it. Building from a checkout also works.

This was a deliberate trade: version numbers that read correctly everywhere a
user actually installs Hermod, against a `go get` path that had never worked in
any published version anyway — the module path was a placeholder until
2026-09-02, so no release before this one could be imported either.

### Why the withdrawn versions are retracted

Two tombstones exist: `v1.7.4` and `v1.8.0`. A tombstone is a tag holding a
`retract` directive and nothing else — no code, no image, no chart. Both are
listed in `.github/tombstones`, which is how the release workflow knows to
publish no artifacts for them.

They exist because Go reads retractions from the go.mod of the **highest release
version**, which makes retracting anything require publishing something above
it. `v1.7.4` was cut to retract the withdrawn `1.x` line. `v1.8.0` was cut
because that turned out not to be enough:

- `v1.8.0-rc.1`, an intermediate candidate withdrawn for the `x/crypto` SSH
  defects, sorts *above* `v1.7.4`, so no directive in `v1.7.4` could reach it.
  `go get github.com/gsoultan/hermod` selected it and installed the vulnerable
  build without complaint.
- `v1.0.0-rc.1` sorts *below* `v1.0.0`, since a pre-release precedes its
  release, so the `[v1.0.0, v1.7.4]` range never covered it either. It needs a
  directive naming it, and that directive has to live in the highest release —
  not in `v1.0.0-rc.1` itself, which is a pre-release and therefore not where Go
  looks.

The retraction is now `[v1.0.0, v1.8.0]` plus `v1.0.0-rc.1` by name, carried by
the `v1.8.0` tombstone. Between them they cover every version the proxy can
serve for this module path.

`v1.0.0-rc.1` — this release — is itself retracted, which is unusual and
deliberate. The proxy holds that version string against an older commit from an
earlier attempt at this reset, and re-tagging cannot displace it, so a Go user
asking for it would receive code without the SSH denial-of-service fix above.
Failing loudly is the better outcome. The image, chart and binaries are freshly
built from this commit, carry no such history, and are published normally.

### Breaking

- **The module path is now `github.com/gsoultan/hermod`.** It was
  `github.com/user/hermod`, a placeholder that matched no repository, so
  `go get`, `go install` and importing Hermod as a library all failed with a
  path mismatch regardless of which version you asked for. Nothing could import
  Hermod at any version, so there was no importer for the change to break —
  which is why it happens here rather than being carried forward.
- **Go 1.27 is required to build.** `go.mod` declares `go 1.27.0`.
- **`hermod.TwoPhaseCommit.Prepare` takes a transaction ID:**
  `Prepare(ctx context.Context, txID string) (string, error)`. The coordinator
  now names a transaction and records the name *before* a participant is asked
  to hold it, so a crash between those two steps leaves a name that recovery can
  look for. Previously the participant chose the name and returned it, and a
  crash in that window left a prepared transaction pinned in the database with
  nothing on record pointing at it. In-tree this affects only the PostgreSQL
  sink; any out-of-tree implementation needs the new parameter.
- **Pebble is refused as a metadata store.** `--db-type=pebble` now exits with an
  explanation instead of starting. It never satisfied the metadata store's
  requirements, and previously reported itself as configured while failing to be
  one.

### Changed behaviour you will notice in production

These are corrections, but each one changes something an operator can see. None
of them need action; all of them are worth reading before you deploy.

- **A failed dead-letter park no longer counts as a delivery.** When a message
  could not be delivered *and* could not be written to the DLQ, the engine
  acknowledged it anyway and the record was gone. It is now retained. On a
  deployment with a misconfigured or unreachable DLQ this appears as replication
  slot or queue growth that was not there before — that growth is the data the
  previous behaviour was discarding.
- **Resume cursors advance on acknowledgement, not on read**, across thirteen
  database and OData sources (including SQLite, Oracle, MongoDB, Dynamics 365 and
  SAP). A crash between reading a batch and the sinks writing it no longer skips
  those rows on restart. The trade is at-least-once behaviour where the previous
  code was accidentally at-most-once: a restart may now redeliver a batch that
  was already written. Sinks with upsert semantics absorb this; append-only sinks
  may see duplicates.
- **Outbound HTTP requests time out.** Requests that previously used a client
  with no timeout are now bounded, and WebAssembly modules are fetched through
  the client that carries the SSRF guard. A remote host that accepts a connection
  and never answers now fails the request instead of holding a worker forever.
- **Per-message delivery logging moved from `Info` to `Debug`.** Steady-state log
  volume drops sharply. Raise the level if you were counting those lines.

### Hardening

- The HTTP API server has read-header, idle and header-size limits; it had none,
  and was answerable to a slowloris client.
- The gRPC server has a concurrent-stream ceiling, a receive-size limit, an idle
  timeout and a keepalive enforcement policy; it had none.
- Oracle and Snowflake identifiers are quoted the way those dialects fold case
  (upper), rather than the way PostgreSQL does (lower).
- `scripts/security-check.sh` fails when a `-run` pattern matches no tests, so a
  renamed test can no longer turn a security claim into a green tick that checks
  nothing.
- CI runs the browser security specs, the race detector within the runner's
  memory budget, and `govulncheck` in a job with the swap it needs.

### Added

- MQTT source, tested against a real broker and promoted to GA.
- Live-server integration tests for the Oracle sink and source, and the MSSQL
  sink against Azure SQL Edge.
- The UI moved to Tailwind v4; a pasted URL can configure a database connector,
  and transformation nodes explain themselves in the form.

### Known gaps

Stated here rather than discovered later. All three are also in `README.md` or
`SECURITY.md`.

- **Snowflake is the one identifier fix never watched failing against a real
  server.** No warehouse is reachable from CI, so the Snowflake half of the
  case-folding fix is inference from documented behaviour rather than
  observation. See `SECURITY.md`.
- **The MSSQL source lacks coverage, not capability.** It reads `CHANGETABLE`
  and emits updates and deletes, but no live SQL Server runs in CI.
- **Five social connectors still advance their cursor on read** — Twitter/X,
  LinkedIn, Facebook, Instagram and TikTok. Each drives a vendor pagination token
  whose semantics differ per API, and no test here can exercise them, so they
  were left alone rather than changed mechanically. Treat a restart as
  potentially lossy for these. They are Experimental in `README.md`.

[1.18.0]: https://github.com/gsoultan/hermod/releases/tag/v1.18.0
[1.17.0]: https://github.com/gsoultan/hermod/releases/tag/v1.17.0
[1.16.2]: https://github.com/gsoultan/hermod/releases/tag/v1.16.2
[1.16.1]: https://github.com/gsoultan/hermod/releases/tag/v1.16.1
[1.16.0]: https://github.com/gsoultan/hermod/releases/tag/v1.16.0
[1.15.2]: https://github.com/gsoultan/hermod/releases/tag/v1.15.2
[1.15.1]: https://github.com/gsoultan/hermod/releases/tag/v1.15.1
[1.15.0]: https://github.com/gsoultan/hermod/releases/tag/v1.15.0
[1.14.1]: https://github.com/gsoultan/hermod/releases/tag/v1.14.1
[1.14.0]: https://github.com/gsoultan/hermod/releases/tag/v1.14.0
[1.13.0]: https://github.com/gsoultan/hermod/releases/tag/v1.13.0
[1.12.0]: https://github.com/gsoultan/hermod/releases/tag/v1.12.0
[1.11.0]: https://github.com/gsoultan/hermod/releases/tag/v1.11.0
[1.10.0]: https://github.com/gsoultan/hermod/releases/tag/v1.10.0
[1.9.1]: https://github.com/gsoultan/hermod/releases/tag/v1.9.1
[1.9.0]: https://github.com/gsoultan/hermod/releases/tag/v1.9.0
[1.8.1]: https://github.com/gsoultan/hermod/releases/tag/v1.8.1
[1.8.0]: https://github.com/gsoultan/hermod/releases/tag/v1.8.0
[1.7.0]: https://github.com/gsoultan/hermod/releases/tag/v1.7.0
[1.6.0]: https://github.com/gsoultan/hermod/releases/tag/v1.6.0
[1.5.0]: https://github.com/gsoultan/hermod/releases/tag/v1.5.0
[1.4.0]: https://github.com/gsoultan/hermod/releases/tag/v1.4.0
[1.3.0]: https://github.com/gsoultan/hermod/releases/tag/v1.3.0
[1.2.0]: https://github.com/gsoultan/hermod/releases/tag/v1.2.0
[1.1.0]: https://github.com/gsoultan/hermod/releases/tag/v1.1.0
[1.0.0]: https://github.com/gsoultan/hermod/releases/tag/v1.0.0
[1.0.0-rc.2]: https://github.com/gsoultan/hermod/releases/tag/v1.0.0-rc.2
[1.0.0-rc.1]: https://github.com/gsoultan/hermod/releases/tag/v1.0.0-rc.1
