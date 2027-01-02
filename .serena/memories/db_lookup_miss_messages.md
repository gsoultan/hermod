# What a DB Lookup miss says

`db_lookup: no value for key path "" against table ""` was a query-mode (or where-clause) lookup that **ran and
returned no row** with `onMiss: fail`. Such a node has no keyField and no table; every miss was described as a
table/key lookup. Reported 2027-01-02. Nothing was wrong with the query path itself.

- `lookupAsked.noRow` (`pkg/comm/transformer/lookup/onmiss.go`) describes what ran: query, where clause (it wins over
  the key, as in `tableLookupQuery`), or key. It names `{{ }}` tokens that were empty, never the statement or the
  bound values (a query can carry a resolved secret). Built only for `missFail`: it resolves every token again.
- `emptyQueryTokens` reads tokens through `sqlutil.ParameterizeTemplateWith`, not `evaluator.EmptyTokens`, because only
  the former strips `source.` and takes quoted literals as written.
- `emptyColumnError` (from `columnValue`): the row was found, the single Value Column is NULL or absent. Still a miss
  under every `onMiss` policy; `Transform` must catch it before `lookupTimeoutError`.
- Batched lookups cannot tell a NULL column from no row; they still say "no row".
- Tests: `db_lookup_miss_message_test.go`.
