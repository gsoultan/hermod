#!/usr/bin/env bash
#
# Verifies when scripts/security-check.sh runs the vulnerability scan. CI gates
# on that scan in a step of its own, with a memory limit and a time limit, and
# security-check.sh then ran it a second time with neither. The scan needs most
# of a 16GB runner, so the second one sometimes took the runner down after 50
# minutes, with no log.
#
#   ./scripts/security-check_test.sh

set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CHECK="$REPO_ROOT/scripts/security-check.sh"

if [[ -t 1 ]]; then
  GREEN=$'\033[32m'; RED=$'\033[31m'; RESET=$'\033[0m'
else
  GREEN=""; RED=""; RESET=""
fi

FAILURES=0
pass() { echo "  ${GREEN}✓${RESET} $*"; }
fail() { echo "  ${RED}✗${RESET} $*" >&2; FAILURES=$((FAILURES + 1)); }

FAKE="$(mktemp -d)"
trap 'rm -rf "$FAKE"' EXIT
mkdir "$FAKE/bin"

# Stand-ins that record their name and succeed. go also answers `go env
# GOPATH`, because security-check.sh puts GOPATH/bin first on PATH and the real
# tools there would otherwise run.
cat > "$FAKE/bin/go" <<'EOS'
#!/usr/bin/env bash
if [[ "$1" == "env" ]]; then echo "$FAKE"; exit 0; fi
echo "go $1" >> "$FAKE/calls"
EOS
cat > "$FAKE/bin/govulncheck" <<'EOS'
#!/usr/bin/env bash
echo govulncheck >> "$FAKE/calls"
printf '{"config": {}}'
EOS
cat > "$FAKE/bin/golangci-lint" <<'EOS'
#!/usr/bin/env bash
echo golangci-lint >> "$FAKE/calls"
EOS
chmod +x "$FAKE/bin/"*

# run <args...> — runs the script against the stand-ins; sets OUT and STATUS.
run() {
  : > "$FAKE/calls"
  OUT="$(FAKE="$FAKE" PATH="$FAKE/bin:$PATH" "$CHECK" "$@" 2>&1)" && STATUS=0 || STATUS=$?
}

# expect <description> <command...> — passes when the command succeeds.
expect() {
  local desc="$1"; shift
  if "$@"; then
    pass "$desc"
  else
    fail "$desc (exit $STATUS)"
    echo "      ${OUT//$'\n'/$'\n      '}" >&2
  fi
}
called()     { grep -qx "$1" "$FAKE/calls"; }
not_called() { ! called "$1"; }
exited()     { [[ "$STATUS" -eq "$1" ]]; }
said()       { [[ "$OUT" == *"$1"* ]]; }

echo "security-check.sh"

run
expect "passes when every check passes" exited 0
expect "scans for vulnerabilities by default" called govulncheck

run --skip-vuln
expect "--skip-vuln passes when every other check passes" exited 0
expect "--skip-vuln does not scan" not_called govulncheck
expect "--skip-vuln says the scan was skipped" said "skipped by --skip-vuln"
expect "--skip-vuln still runs the tests" called "go test"
expect "--skip-vuln still runs the linter" called golangci-lint

# A misspelt flag that is ignored runs the scan it was meant to skip.
run --skip-vulns
expect "refuses an unknown option" exited 2

if [[ "$FAILURES" -gt 0 ]]; then
  echo "${RED}$FAILURES failure(s)${RESET}" >&2
  exit 1
fi
echo "${GREEN}all passed${RESET}"
