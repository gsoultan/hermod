# DB Lookup query-plan & index check (`internal/advisor/queryplan`)

Tuning tab → "Lookup queries and indexes" → `POST /api/workflows/{id}/insights/lookup-plans`
(EditorOnly, audit `LOOKUP_PLAN_CHECK`). Works on the stored workflow, running or not.

## Pieces
- `pkg/comm/transformer/lookup/statement.go`: `LookupStatement(config, driver)` builds the SQL a node
  sends through the node's own builders (query mode: `ParameterizeTemplateWith`; table mode:
  `tableLookupQuery`, split out of `lookupSQL`). `LookupTarget` resolves source + dialect and refuses
  CDC sources exactly like the node.
- `plan.go`: `ParsePlan` reads EXPLAIN (VERBOSE, FORMAT JSON). VERBOSE is needed: schema names and
  alias-qualified columns. Join conds (Hash/Merge/Join Filter) are attached to the scans whose alias
  they reference; a merge join's Seq Scan has no Filter of its own.
- `assess.go`: pure rules on Scan + catalog. Only Seq Scans on tables >= 10k rows (reltuples; -1 =
  never analyzed = unknown, not small) produce proposals. Rules: wrapped_column (expression index,
  alias stripped, `TRIM(BOTH FROM lower(col))` as PG deparses btrim), leading_wildcard (pg_trgm GIN),
  jsonb_index (GIN, jsonb_path_ops for @>), wrong_index_type (range on hash-only → btree),
  missing_index (composite btree, eq first, range last), index_not_chosen, index_used, small_table.
- `pg.go` `Run`: BEGIN READ ONLY; SET LOCAL statement_timeout 5s + plan_cache_mode=force_generic_plan;
  SQL `PREPARE <random> AS q` via **ExecParams** (extended protocol ⇒ server refuses 2 statements);
  `EXPLAIN (VERBOSE, FORMAT JSON) EXECUTE name(NULL,...)`; DEALLOCATE (outlives rollback); ROLLBACK.
- `lookups.go` `CheckLookups`: all db_lookup nodes, 4 at a time, 15s each; Postgres (`pgx`) only.

## Things measured, do not relearn
- EXPLAIN (GENERIC_PLAN) with bound NULL params gives a bogus "One-Time Filter: false" plan.
- pgx simple-protocol mode interpolates `$1` client-side ("insufficient arguments"); a no-arg
  `db.ExecContext` runs multi-statement text, so it must not be used for the PREPARE.
- Protocol-level Prepare + SQL EXECUTE fails behind PgBouncer >=1.21 with max_prepared_statements>0
  (it renames statements: 26000). SQL-level PREPARE passes through. Tested: direct PG16, PgBouncer
  1.22 transaction mode with tracking 0 and 100.
- Every proposed index in the tests was created on PG16 and confirmed used by the planner.

## Tests
Unit fixtures are real PG16 plans in `internal/advisor/queryplan/testdata/`. Integration:
`POSTGRES_DSN=... go test -tags integration ./internal/advisor/queryplan/` (through PgBouncer add
`default_query_exec_mode=exec`). UI: `ui/src/__tests__/tuningLookupPlans.test.tsx`.

## date_trunc range rewrite and the SQL builder speed check
- `truncRange` (assess.go) turns `date_trunc('unit', col) = v` into `col >= (v) AND col < v' + interval '1 unit'`
  when an index on `col` is defeated; `Finding.Rewrite`. A parameter `v` ($n or {{tmpl}}) MUST be
  `CAST(v AS <col type>)` in the upper bound: `$2 + interval` makes PG type $2 as interval
  ("operator does not exist: timestamp < interval"). Column types come from `Table.Columns`
  (json_object_agg in catalogQuery, `json:"-"`). No type → no rewrite.
- `rewrite.go` `RewriteTruncEquality(query, typeOf)` rewrites the text as written (templates kept,
  literals/comments/{{}} skipped, RHS ends at top-level AND/OR/ORDER/... or unmatched `)`),
  parenthesised so NOT/OR around it still hold.
- `Check.Cost` = root Total Cost (planner units, not time).
- `POST /api/sources/query/speed-check` (advisor/transport/http/speedcheck.go): same body as
  `/api/sources/query`; offers `rewritten` only if a finding has a Rewrite AND the rewritten
  statement plans; returns `rewritten_cost`. UI: `sqlBuilder/SpeedCheckPanel.tsx`, shared
  `components/queryplan/PlanFinding.tsx`.

## Text advice and the automatic check (`internal/advisor/querytext`)
- `querytext.Lint(query, Options{Planned})` reads the statement's tokens (comments dropped; literals,
  quoted identifiers and `{{}}` are single tokens). Rules and when they fire: table in
  `docs/workflows.md` ("Checking a query's speed while writing it"). `Planned: true` drops
  `leading_wildcard` and `function_on_column`: on PostgreSQL the plan decides those.
- `RewriteNotIn` turns `x NOT IN (SELECT y FROM t [WHERE c])` into NOT EXISTS only when x is a
  template/param or qualified (a bare x could bind to the subquery's table), y is a column, and the
  subquery is one table with at most a WHERE. Verified on PG16: same rows; NOT IN cost 53.5M vs 5.8k
  once the subquery's rows exceed work_mem (no hashed SubPlan).
- speed-check: non-PG answers 200 with `planned:false` and text findings only, no DB touched, not
  audited. PG appends text findings after the plan's.
- The builder runs the check by itself 1.2s after the statement stops changing (`AUTO_CHECK_DELAY_MS`),
  silently on failure; `suggestionCount` (non-`ok`, not `unknown_table`) drives "Speed (n)" and the
  "n ways to make this faster · Show" line. Nothing is shown when the count is 0.
- Every PG automatic check writes a `SQL_SPEED_CHECK` audit entry, as a clicked one does.
