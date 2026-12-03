### PostgreSQL sslmode is read leniently, everywhere Hermod parses a PostgreSQL string

libpq, pgx and caduceus accept only `disable, allow, prefer, require, verify-ca, verify-full`.
The connector forms' SSL Mode is free text, usually a `{{secret.NAME}}`, so connectors can hold
`disabled`, `off`, `false`, `Disable` and the like; caduceus then fails every connection with
`sslmode "disabled" is not one of ...` (pgx failed the same, as "sslmode is invalid").

- `pgxutil.CanonicalSSLMode` maps a mode to its canonical name (case-insensitive) and the
  "no TLS" aliases (`disabled off false no none 0`) to `disable`, the "TLS on" aliases
  (`required enabled on true yes 1`) to `require`, never weaker. Anything else is left for the
  driver to refuse. `pgxutil.NormalizeSSLMode` rewrites a URL or keyword/value string.
- Applied in: `stripPoolerParams` (so `ParseConfig`, `ParseWireConfig`, `ParsePoolConfig`,
  `Database`, the Pooler), the `pgdriver.Driver` wrapper registered as `pgx`/`postgres` (every
  `sql.Open("pgx", ...)`: Test Connection, sampling, SQL sinks, advisor), the yugabyte source's
  direct `caduceus.Connect`, and `factory.BuildConnectionString`.
- A new PostgreSQL entry point that parses a raw string must go through one of these.
- UI: SSL Mode stays a ReferenceInputs text field, because users fill it with a
  `{{secret.NAME}}` reference; the secret resolves (`Registry.resolveSecrets`) before
  `BuildConnectionString`, so the server mapping covers the secret's value, trailing newline
  included. `ui/src/lib/sslMode.ts` (mirror of the server mapping) canonicalises a pasted URL's sslmode.
- caduceus stays libpq-strict on purpose; the leniency is Hermod's.
