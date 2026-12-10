#!/usr/bin/env bash
# Tests for frontend-audit.sh: a stub `bun` records the flags, so the exception
# file's parsing and validation can be asserted without the npm advisory API.
# Run in CI by the "Release verification" job.
set -uo pipefail

here=$(cd "$(dirname "$0")" && pwd)
script="$here/frontend-audit.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

check() { # check <name> <want-exit> <got-exit>
  if [ "$2" = "$3" ]; then
    echo "ok   $1"
  else
    echo "FAIL $1: want exit $2, got $3 -- $(cat "$work/out" 2>/dev/null)"
    failures=$((failures + 1))
  fi
}

check_contains() { # check_contains <name> <pattern>; matches the job's stdout
  if grep -qF -- "$2" "$work/out"; then
    echo "ok   $1"
  else
    echo "FAIL $1: output lacks '$2' -- $(cat "$work/out")"
    failures=$((failures + 1))
  fi
}

check_absent() { # check_absent <name> <pattern>; the opposite of check_flags
  if grep -qF -- "$2" "$work/log"; then
    echo "FAIL $1: bun was called with '$2' -- $(cat "$work/log")"
    failures=$((failures + 1))
  else
    echo "ok   $1"
  fi
}

check_flags() { # check_flags <name> <pattern>; matches what bun was called with
  if grep -qF -- "$2" "$work/log"; then
    echo "ok   $1"
  else
    echo "FAIL $1: bun was not called with '$2' -- $(cat "$work/log" 2>/dev/null)"
    failures=$((failures + 1))
  fi
}

mkdir -p "$work/bin" "$work/repo/.github/scripts" "$work/repo/web"
cp "$script" "$work/repo/.github/scripts/frontend-audit.sh"
cat >"$work/bin/bun" <<'STUB'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"$AUDIT_LOG"
printf 'registry=%s\n' "${NPM_CONFIG_REGISTRY:-}" >>"$AUDIT_LOG"
exit "${STUB_EXIT:-0}"
STUB
chmod +x "$work/bin/bun"

audit() { # audit [ignore-file-content...]; output in $work/out
  : >"$work/log"
  rm -f "$work/repo/.github/bun-audit-ignore"
  if [ "$#" -gt 0 ]; then
    printf '%s\n' "$1" >"$work/repo/.github/bun-audit-ignore"
  fi
  (
    cd "$work/repo" || exit 99
    env PATH="$work/bin:$PATH" AUDIT_LOG="$work/log" STUB_EXIT="${STUB_EXIT:-0}" \
      bash .github/scripts/frontend-audit.sh
  ) >"$work/out" 2>&1
  echo $?
}

STUB_EXIT=0
check "no exceptions file still audits" 0 "$(audit)"
check_flags "no registry override by default" "registry="

BANGZI_AUDIT_REGISTRY=https://registry.npmjs.org audit >/dev/null
check_flags "the audit registry override reaches bun" "registry=https://registry.npmjs.org"
check_flags "the bare audit runs" "audit"

audit "GHSA-aaaa-bbbb-cccc   not reachable from our code" >/dev/null
check_flags "an exception becomes an --ignore flag" "--ignore=GHSA-aaaa-bbbb-cccc"
check_contains "the count is reported" "applying 1 exception(s)"

audit "# a comment

GHSA-1111-2222-3333  first, with a trailing # note
CVE-2026-0001  second
" >/dev/null
check_contains "comments and blanks are skipped" "applying 2 exception(s)"
check_flags "the first id is passed" "--ignore=GHSA-1111-2222-3333"
check_flags "a CVE id is accepted" "--ignore=CVE-2026-0001"
check_absent "the trailing note does not reach bun" "first"

check "a malformed id is refused" 1 "$(audit 'not-an-id  because')"
check_contains "the refusal names the file" "bun-audit-ignore"

STUB_EXIT=1
check "a reported advisory fails the job" 1 "$(audit)"

if [ "$failures" -ne 0 ]; then
  echo "frontend-audit.test.sh: $failures case(s) failed"
  exit 1
fi
echo "frontend-audit.test.sh: all cases passed"
