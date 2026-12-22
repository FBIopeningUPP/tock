#!/usr/bin/env bash
# Drive real flows through the TUI and re-read config.toml after each one:
# settings, the plan goal, and crate create/rename/members/delete.
set -u
cd "$(dirname "$0")/../.." || exit 1
BIN=${TOCK_BIN:-$(command -v tock)}
SANITY_DIR=${SANITY_DIR:-$(mktemp -d)}
CFG=$SANITY_DIR/flow.toml
export TOCK_CONFIG=$CFG XDG_CACHE_HOME=$SANITY_DIR/cache
mkdir -p "$SANITY_DIR"
fail=0

seed() {
  printf 'daily_goal_hours = 8.0\ntimezone = "Asia/Kolkata"\nstart_range = "all time"\nfirst_tracked = "2025-11-23"\n' >"$CFG"
}
drive() { TOCK_BIN=$BIN python3 scripts/sanity/drive.py "$1"; }
expect() {
  name=$1 want=$2
  if grep -qF -- "$want" "$CFG"; then echo "ok   $name"; else
    echo "FAIL $name: wanted '$want' in"; sed -n 1,12p "$CFG"; fail=1
  fi
}
absent() {
  name=$1 want=$2
  if grep -qF -- "$want" "$CFG"; then echo "FAIL $name: still has '$want'"; fail=1; else echo "ok   $name"; fi
}

seed; drive ',|l';                          expect "settings: goal +0.5" "daily_goal_hours = 8.5"
seed; drive ',\r|\x15|6|\r';                expect "settings: goal typed" "daily_goal_hours = 6.0"
seed; drive ',|j|h';                        expect "settings: range back" 'start_range = "90d"'
seed; drive ',|j|l';                        expect "settings: range forward" 'start_range = "7d"'
seed; drive '5|p|\x15|50h by 2027-06-01|\r'; expect "plan: enter saves" "target_hours = 50.0"
seed; drive '5|p|\x15|40h by 2027-05-01|\r|s'; expect "plan: s re-saves" "target_hours = 40.0"
seed; drive '3|n|alpha|\r| |\r';            expect "crates: create" 'name = "alpha"'
seed; "$BIN" crates add alpha hct,casinc >/dev/null 2>&1; drive '3|e|\x15|beta|\r'; expect "crates: rename" 'name = "beta"'
seed; "$BIN" crates add alpha hct >/dev/null 2>&1; drive '3|m|\r'; expect "crates: members kept" 'projects = ["hct"]'
seed; "$BIN" crates add alpha hct >/dev/null 2>&1; drive '3|x|y'; absent "crates: delete" 'name = "alpha"'

seed; "$BIN" crates add alpha hct >/dev/null 2>&1
if [ -n "$("$BIN" crates 2>/dev/null | grep -F alpha)" ]; then echo "ok   cli sees crate"; else echo "FAIL cli sees crate"; fail=1; fi
"$BIN" goal 6.5 >/dev/null 2>&1
expect "cli goal round trip" "daily_goal_hours = 6.5"

echo "FLOW AUDIT $([ $fail -eq 0 ] && echo PASS || echo FAIL)"
exit $fail
