#!/usr/bin/env bash
# Audit the frontend dependencies, with the exceptions file applied.
#
# `bun audit` reads the lockfile and asks the npm advisory API about it, so it
# does not need node_modules or a build. It exits non-zero when it reports
# anything, which is what makes it usable as a gate.
#
# Exceptions live in .github/bun-audit-ignore, one advisory per line, and are
# passed through as --ignore flags. The file exists so waiving an advisory is a
# reviewable diff instead of an inline flag nobody notices: each entry names the
# advisory and why it does not apply here.
#
# The advisory API exists only on the public npm registry, so a machine pointed
# at a mirror (npmmirror, Artifactory, a corporate proxy) gets a 404 here rather
# than an audit. BANGZI_AUDIT_REGISTRY overrides the registry for this call
# alone; CI needs no override because it already talks to the public one.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
ignore_file="$root/.github/bun-audit-ignore"

if ! command -v bun >/dev/null 2>&1; then
  echo "frontend-audit: bun is not on PATH" >&2
  exit 1
fi

args=()
if [ -f "$ignore_file" ]; then
  while IFS= read -r line || [ -n "$line" ]; do
    # Strip a trailing comment and surrounding whitespace, then take the first
    # field: the advisory id. Blank lines and comments leave nothing behind.
    line=${line%%#*}
    # shellcheck disable=SC2086 # deliberate word splitting: id, then prose
    set -- $line
    [ "$#" -eq 0 ] && continue
    case "$1" in
      GHSA-*|CVE-*) args+=("--ignore=$1") ;;
      *)
        echo "frontend-audit: $ignore_file: '$1' is not a GHSA or CVE id" >&2
        exit 1
        ;;
    esac
  done <"$ignore_file"
fi

if [ -n "${BANGZI_AUDIT_REGISTRY:-}" ]; then
  export NPM_CONFIG_REGISTRY="$BANGZI_AUDIT_REGISTRY"
  echo "frontend-audit: auditing against $BANGZI_AUDIT_REGISTRY"
fi

cd "$root/web"
if [ "${#args[@]}" -eq 0 ]; then
  echo "frontend-audit: no exceptions; auditing every advisory"
  bun audit
else
  echo "frontend-audit: applying ${#args[@]} exception(s) from .github/bun-audit-ignore"
  bun audit "${args[@]}"
fi
