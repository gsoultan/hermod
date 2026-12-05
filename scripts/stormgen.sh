#!/usr/bin/env bash
#
# Regenerates the storm code for the platform tables declared in
# internal/storage/sql/stormmodel: one tree per metadata-store engine,
# because storm fixes the SQL dialect at generate time and Hermod picks its
# database at start-up (internal/storage/sql/storm.go chooses the tree).
#
#   scripts/stormgen.sh           regenerate
#   scripts/stormgen.sh --check   regenerate, and fail if that changed anything
#
# storm is pinned by go.mod's `tool` line, so the generator is always the
# version of the runtime the code links against. Generated files get the
# Hermod copyright header, which copyright_header_test.go requires of every
# .go file; storm's own "Code generated" line follows it.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

out=internal/storage/sql/stormgen
# dialect:directory. MySQL and SQL Server have no tree: the metadata tables do
# not initialise on either (see newStormTables).
targets=("postgres:$out/pg" "sqlite:$out/lite")

header="$(sed -n '1,9p' internal/storage/sql/agents.go)"
if [[ "$header" != "// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved."* ]]; then
	echo "stormgen: could not read the copyright header from internal/storage/sql/agents.go" >&2
	exit 1
fi

for t in "${targets[@]}"; do
	dialect="${t%%:*}"
	dir="${t#*:}"
	rm -rf "$dir"
	go tool storm generate -dialect "$dialect" "$dir"
done

find "$out" -name '*.gen.go' -print0 | while IFS= read -r -d '' f; do
	if ! head -1 "$f" | grep -q '^// Copyright'; then
		{ printf '%s\n\n' "$header"; cat "$f"; } >"$f.tmp"
		mv "$f.tmp" "$f"
	fi
done

if [[ "${1:-}" == "--check" ]]; then
	if ! git diff --quiet -- "$out" || [[ -n "$(git ls-files --others --exclude-standard -- "$out")" ]]; then
		git status --short -- "$out" >&2
		echo "stormgen: the generated storm code is stale; run scripts/stormgen.sh and commit it" >&2
		exit 1
	fi
fi
