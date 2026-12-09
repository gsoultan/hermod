# Redis connections: parsing and "what to check"

Both Redis sinks (`redis` stream, `redis_set`) and the Redis Set transformation read
their connection through `rediskv.ParseConn` (`pkg/infra/rediskv/conn.go`): `addr`
is `host:port`, a bare host (port 6379 added), or a `redis://`/`rediss://` URL;
`username`, `password`, `db`, `tls` fields override the URL. An empty `addr` is a
config error. Before 2026-11-13 the stream sink passed it to go-redis, which dialled
`localhost:6379` and reported "connection refused" for a server nobody named. The
stream sink now builds from `redis.New(cfg, formatter)`; `NewRedisSink` delegates.

`rediskv.ExplainConnError(conn, err)` wraps a reach/login failure in `*ConnError`
(`Unwrap` keeps `errors.Is(err, syscall.ECONNREFUSED)`), whose text is
`cannot connect to Redis at <addr>: <cause>` then `What to check:` lines covering
both Hermod's settings and redis.conf: refused (running, `port`, `bind`,
protected-mode, firewall, Docker localhost), DNS, timeout, server refusals, and
TLS/x509/certificate errors (TLS mismatch, cert host name). **Server refusals are
classified by the `*redis.Error` reply's `Kind`** (caduceus): NOAUTH, WRONGPASS
(requirepass, ACL), DENIED (protected-mode), NOPERM (ACL SETUSER); ERR is read by its
message only for maxclients and a pre-6 "invalid password". A plain error whose text
merely starts with NOAUTH is not a reply and gets no guidance. A connection the server
closed without a reply (`errors.Is` io.EOF/ErrUnexpectedEOF/ECONNRESET/EPIPE, which
caduceus wraps in `*redis.ConnError`) is explained by `conn.TLS`: TLS off points at a
TLS-only port (`tls-port` with `port 0`, managed Redis) and suggests turning Use TLS on;
TLS on (toggle or rediss://) points at a plain server. Both add a Docker published port
with a stopped container / proxy with no backend, and the Redis log. Before 2026-11-19
every EOF got the TLS-setup list, which read as "you chose TLS" with the toggle off.
Other errors pass through unchanged.

A refusal on accept (`-DENIED ...` in protected-mode, `-ERR max number of clients`)
comes back from caduceus as the login's `*redis.Error`: caduceus reads it as HELLO's
reply and returns it, unlike go-redis, which took it for "no HELLO" and reported the
next command's EOF. The `greeting` dial/process hook Hermod had for go-redis is gone
(removed with the move to caduceus, 2026-12); `TestPingReportsProtectedModeInsteadOfEOF`
and `TestPingReportsMaxClientsInsteadOfEOF` pin the behaviour.

The message has newlines; the sink and source wizards render the Test Connection
alert with `white-space: pre-line`. A redis:// URL's password is kept out of every
error (a `*url.Error` quotes the raw URL), because errors reach the workflow status
and the "Workflow Error" alert (see connector_errors_quote_their_url.md).
