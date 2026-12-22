#!/usr/bin/env bash
# Exercise every CLI command and check each --json flag emits valid JSON.
# Needs a live Hackatime key in ~/.wakatime.cfg; uses a throwaway config.
set -u
cd "$(dirname "$0")/../.." || exit 1
BIN=${TOCK_BIN:-$(command -v tock)}
SANITY_DIR=${SANITY_DIR:-$(mktemp -d)}
export TOCK_CONFIG=$SANITY_DIR/config.toml XDG_CACHE_HOME=$SANITY_DIR/cache NO_COLOR=1
mkdir -p "$SANITY_DIR"
fail=0

check() { # name, expected exit, command...
  name=$1 want=$2
  shift 2
  out=$("$@" 2>&1)
  code=$?
  if [ "$code" != "$want" ]; then
    echo "FAIL $name exit=$code want=$want"; echo "$out" | head -3; fail=1
  else
    echo "ok   $name"
  fi
}

jsoncheck() {
  name=$1
  shift
  if "$@" 2>/dev/null | python3 -c 'import json,sys; json.load(sys.stdin)' 2>/dev/null; then
    echo "ok   $name json"
  else
    echo "FAIL $name invalid json"; fail=1
  fi
}

check "hours"            0 "$BIN" hours 7d
check "hours all"        0 "$BIN" hours all
check "today"            0 "$BIN" today
check "status"           0 "$BIN" status
check "goal read"        0 "$BIN" goal
check "projects"         0 "$BIN" projects 30d
check "catalog"          0 "$BIN" catalog
check "plan"             0 "$BIN" plan --target 50
check "plan no goal"     1 "$BIN" plan
check "report"           0 "$BIN" report 30d
check "sessions"         0 "$BIN" sessions 7d
check "crates"           0 "$BIN" crates
check "doctor"           0 "$BIN" doctor
check "version"          0 "$BIN" version
check "bad range"        1 "$BIN" hours nonsense
check "unknown command"  1 "$BIN" frobnicate
check "crates add usage"  1 "$BIN" crates add
check "bad goal"         1 "$BIN" goal abc

jsoncheck "status"    "$BIN" status --json
jsoncheck "hours"     "$BIN" hours 7d --json
jsoncheck "today"     "$BIN" today --json
jsoncheck "projects"  "$BIN" projects 30d --json
jsoncheck "catalog"   "$BIN" catalog --json
jsoncheck "plan"      "$BIN" plan --target 50 --json
jsoncheck "plan error" "$BIN" plan --json
jsoncheck "report"    "$BIN" report 30d --json
jsoncheck "sessions"  "$BIN" sessions 7d --json

echo "CLI AUDIT $([ $fail -eq 0 ] && echo PASS || echo FAIL)"
exit $fail
