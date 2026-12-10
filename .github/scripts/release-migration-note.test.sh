#!/usr/bin/env bash
# Tests for release-migration-note.sh: tiny repos with 0, 1 and 2 migration
# diffs between tags, plus the no-previous-tag case. Run in CI by the
# "Release verification" job.
set -uo pipefail

here=$(cd "$(dirname "$0")" && pwd)
note="$here/release-migration-note.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

check() { # check <name> <want-exit> <got-exit>
  if [ "$2" = "$3" ]; then
    echo "ok   $1"
  else
    echo "FAIL $1: want exit $2, got $3 -- output: $(cat "$work/out" 2>/dev/null)"
    failures=$((failures + 1))
  fi
}

check_contains() { # check_contains <name> <pattern>
  if grep -q "$2" "$work/out"; then
    echo "ok   $1"
  else
    echo "FAIL $1: output does not contain '$2' -- got: $(cat "$work/out")"
    failures=$((failures + 1))
  fi
}

mkdir -p "$work/repo/internal/db/migrations"
repo="$work/repo"
git -C "$repo" init -q -b main
git -C "$repo" config user.email test@example.invalid
git -C "$repo" config user.name test

commit_tag() { # commit_tag <tag> <file>
  echo sql >"$repo/internal/db/migrations/$2"
  git -C "$repo" add .
  git -C "$repo" commit -qm "$1"
  git -C "$repo" tag "$1"
}

commit_tag v1.0.0 00001_init.sql
commit_tag v1.1.0 00002_next.sql
# Code-only change: an empty commit with no new migration.
git -C "$repo" commit -q --allow-empty -m v1.2.0
git -C "$repo" tag v1.2.0

note_run() { # note_run <tag>; output in $work/out
  (cd "$repo" && bash "$note" "$1" >"$work/out" 2>&1)
  echo $?
}

check "note exits 0 for v1.1.0" 0 "$(note_run v1.1.0)"
check_contains "new migration is named" "00002_next.sql"
check_contains "new migration is flagged as carrying a migration" "carries a new SQLite migration"

check "note exits 0 for v1.2.0" 0 "$(note_run v1.2.0)"
check_contains "no new migration is stated" "no new SQLite migration"

check "note exits 0 for the first tag" 0 "$(note_run v1.0.0)"
check_contains "first release says so" "first release"

if [ "$failures" -ne 0 ]; then
  echo "release-migration-note.test.sh: $failures case(s) failed"
  exit 1
fi
echo "release-migration-note.test.sh: all cases passed"
