#!/usr/bin/env bash
# Tests for go-vulncheck.sh: a stub govulncheck replays a scripted sequence of
# exit codes, so the retry rules can be asserted without the scanner or network.
# Run in CI by the "Release verification" job.
set -uo pipefail

here=$(cd "$(dirname "$0")" && pwd)
script="$here/go-vulncheck.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

check() { # check <name> <want-exit> <got-exit>
  if [ "$2" = "$3" ]; then
    echo "ok   $1"
  else
    echo "FAIL $1: want exit $2, got $3 -- $(cat "$work/out")"
    failures=$((failures + 1))
  fi
}

check_contains() { # check_contains <name> <pattern>
  if grep -qF -- "$2" "$work/out"; then
    echo "ok   $1"
  else
    echo "FAIL $1: output lacks '$2' -- $(cat "$work/out")"
    failures=$((failures + 1))
  fi
}

mkdir -p "$work/bin"
# The stub takes its exit codes from CODES, one per invocation, and records how
# many times it ran.
cat >"$work/bin/govulncheck" <<'STUB'
#!/usr/bin/env bash
printf 'run\n' >>"$RUN_LOG"
codes=${CODES:-0}
n=$(wc -l <"$RUN_LOG" | tr -d ' ')
code=$(printf '%s\n' "$codes" | sed -n "${n}p")
[ -z "$code" ] && code=$(printf '%s\n' "$codes" | tail -1)
exit "$code"
STUB
chmod +x "$work/bin/govulncheck"

run() { # run <codes>; output in $work/out
  : >"$work/log"
  (
    env PATH="$work/bin:$PATH" CODES="$1" RUN_LOG="$work/log" bash "$script"
  ) >"$work/out" 2>&1
  echo $?
}

check "a clean scan passes" 0 "$(run 0)"
check "a clean scan runs once" 1 "$(grep -c run "$work/log")"

check "a finding fails without a retry" 1 "$(run 3)"
check "a finding runs the scanner once" 1 "$(grep -c run "$work/log")"
check_contains "a finding says so" "vulnerabilities were found"

check "a one-off crash passes after the retry" 0 "$(run $'2\n0')"
check "the crash was retried" 2 "$(grep -c run "$work/log")"
check_contains "the retry is explained" "first failure was the scanner"

check "a finding on the retry still fails" 1 "$(run $'2\n3')"

check "a crash that repeats fails" 1 "$(run $'2\n2')"
check_contains "a repeated crash says it is not a finding" "not a vulnerability finding"

if [ "$failures" -ne 0 ]; then
  echo "go-vulncheck.test.sh: $failures case(s) failed"
  exit 1
fi
echo "go-vulncheck.test.sh: all cases passed"
