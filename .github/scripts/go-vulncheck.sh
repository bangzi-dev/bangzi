#!/usr/bin/env bash
# Run govulncheck with a distinction the plain command cannot make.
#
# govulncheck exits 3 when it found a reachable vulnerability and 0 when it
# found none, but any other status is an operational failure -- and the pinned
# scanner (v1.1.4, built against x/tools 0.29) has a nondeterministic SSA panic
# on this codebase under Go 1.27. A crash is not a finding: retrying it once
# keeps an unrelated pull request from going red for a reason that has nothing
# to do with the change, while a real finding still fails immediately and a
# crash that repeats still fails loudly.
#
# Usage: go-vulncheck.sh [govulncheck arguments]
# Defaults to `-show=traces ./...`, which names the path that reaches the symbol.
set -uo pipefail

args=("$@")
if [ "${#args[@]}" -eq 0 ]; then
  args=(-show=traces ./...)
fi

if ! command -v govulncheck >/dev/null 2>&1; then
  echo "go-vulncheck: govulncheck is not on PATH" >&2
  exit 1
fi

run_once() { # run_once; echoes the status
  govulncheck "${args[@]}"
  return $?
}

echo "go-vulncheck: govulncheck ${args[*]}"
run_once
status=$?

case "$status" in
  0)
    echo "go-vulncheck: no reachable vulnerabilities"
    exit 0
    ;;
  3)
    echo "go-vulncheck: vulnerabilities were found (exit 3); not retrying a finding" >&2
    exit 1
    ;;
esac

echo "go-vulncheck: the scanner failed with exit $status (not a finding); retrying once" >&2
run_once
status=$?

case "$status" in
  0)
    echo "go-vulncheck: clean on the retry, so the first failure was the scanner's own crash"
    exit 0
    ;;
  3)
    echo "go-vulncheck: vulnerabilities were found on the retry" >&2
    exit 1
    ;;
  *)
    echo "go-vulncheck: the scanner failed twice (exit $status). This is a tool failure, not a vulnerability finding; the pinned scanner is flaky under this Go version." >&2
    exit 1
    ;;
esac
