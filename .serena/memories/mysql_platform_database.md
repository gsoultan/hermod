### MySQL / MariaDB as the platform database

Until this fix Hermod could not start on either: Init sent the shared DDL unchanged and the
first table failed with error 1170 (TEXT column as a key). It never worked; nothing tested it,
because every `internal/storage/sql` test runs on SQLite.

**One spelling of the schema.** The DDL in `queries.go` stays portable. `prepareQuery` runs
`mysqlQuoteReserved(mysqlDDL(q))` when the driver is `"mysql"` (both `--db-type=mysql` and
`mariadb` map to it). `mysql_ddl.go`:

- CREATE TABLE: TEXT that is a key (inline or table-level PRIMARY KEY/UNIQUE) or has a DEFAULT
  -> `VARCHAR(255)` (MySQL refuses both on TEXT); other TEXT -> `LONGTEXT`, BLOB -> `LONGBLOB`
  (TEXT/BLOB are 64 KiB there); TIMESTAMP -> `DATETIME(6)` (whole seconds, 2038, session tz);
  table suffix `DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin`, so names/ids compare by bytes
  as on SQLite and PostgreSQL ("Admin" and "admin" are two users).
- ALTER TABLE ... ADD COLUMN: same type rule (autoMigrate goes through it).
- CREATE INDEX: `IF NOT EXISTS` dropped (MySQL has none; MariaDB does; Init ignores index
  errors, 1061 on restart). LONGTEXT columns get a `(255)` prefix, found from the DDL by
  `mysqlLongTextColumns`. Before this, no index existed on MySQL at all.
- `mysqlQuoteReserved` backticks lower-case `key`, `schema`, `schemas` in *every* statement,
  outside literals and existing backticks. Keywords are upper case in Hermod's SQL, which is
  what keeps `PRIMARY KEY` / `ON DUPLICATE KEY` untouched. A new column or table named after a
  MySQL reserved word must be added to `mysqlReserved`.

**Connection string.** `storagesql.PlatformDSN(driver, dsn)` is applied by both openers
(`cmd/hermod/storage.go`, `InfraHandler.InitSQLStorage`): forces `parseTime=true` (else DATETIME
is text and no time.Time scans), and sets `sql_mode='STRICT_TRANS_TABLES,ERROR_FOR_DIVISION_BY_ZERO,NO_ENGINE_SUBSTITUTION'`
unless the DSN names one. The driver binds a zero time.Time as `0000-00-00` (go-sql-driver
compat), which MySQL 8's default NO_ZERO_DATE refuses (1292); it reads back as the zero time.

**Verify:** `HERMOD_INTEGRATION=1 MYSQL_DSN='root:pw@tcp(127.0.0.1:3306)/' go test -tags
integration ./internal/storage/sql/ -run MySQLPlatform` (makes and drops its own database), on
both MySQL 8.x and MariaDB 10.5+/11. The package's SQLite tests also pass against MySQL when
their opener is swapped, except those that use PRAGMA/sqlite_master/their own TEXT-keyed DDL.
