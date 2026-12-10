#!/usr/bin/env bash
# Tests for sync-plugins-host-api.sh against throwaway git repositories: a
# "bangzi" checkout whose HostAPIVersion moves between two tags, and a bare
# "plugins" origin seeded with the files the script mirrors. `gh` is stubbed, so
# the pull-request side is asserted rather than performed.
#
# Run in CI by the "Release verification" job.
set -uo pipefail

here=$(cd "$(dirname "$0")" && pwd)
script="$here/sync-plugins-host-api.sh"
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

check_contains() { # check_contains <name> <pattern> <file>
  if grep -qF -- "$2" "$3"; then
    echo "ok   $1"
  else
    echo "FAIL $1: $3 lacks '$2' -- $(cat "$3" 2>/dev/null | head -5)"
    failures=$((failures + 1))
  fi
}

check_lacks() { # check_lacks <name> <pattern> <file>
  if grep -qF -- "$2" "$3"; then
    echo "FAIL $1: $3 should not contain '$2'"
    failures=$((failures + 1))
  else
    echo "ok   $1"
  fi
}

git_init() { # git_init <dir>
  git -C "$1" init -q -b main
  git -C "$1" config user.email test@example.invalid
  git -C "$1" config user.name test
}

# --- a bangzi checkout with two tags ---------------------------------------
bangzi="$work/bangzi"
mkdir -p "$bangzi/internal/plugin/manifest" "$bangzi/.github/scripts"
git_init "$bangzi"
# The script resolves the repository root from its own location, so it is copied
# into the fixture checkout rather than run from this one.
cp "$script" "$bangzi/.github/scripts/"
write_manifest() { # write_manifest <version>
  cat >"$bangzi/internal/plugin/manifest/manifest.go" <<GO
package manifest

const (
	// HostAPIVersion is the host API version this build implements.
	HostAPIVersion = "$1"
)
GO
}
printf '.github/\n' >"$bangzi/.gitignore"
write_manifest 1.2.0
git -C "$bangzi" add -A && git -C "$bangzi" commit -qm "1.2.0" && git -C "$bangzi" tag v0.1.0
write_manifest 1.3.0
git -C "$bangzi" add -A && git -C "$bangzi" commit -qm "1.3.0"
git -C "$bangzi" tag v0.2.0
write_manifest 2.0.0
git -C "$bangzi" add -A && git -C "$bangzi" commit -qm "2.0.0"
git -C "$bangzi" tag v0.3.0

# --- a bare plugins origin ------------------------------------------------
seed="$work/seed"
mkdir -p "$seed/devkit"
git_init "$seed"
cat >"$seed/devkit/validate.js" <<'JS'
const path = require('node:path');
const HOST_API_VERSION = '1.2.0';
module.exports = { HOST_API_VERSION };
JS
cat >"$seed/devkit/host.d.ts" <<'TS'
// Type declarations for the Bangzi plugin host API (hostApiVersion 1.x).
//
// Unrelated text that must survive.
TS
cat >"$seed/devkit/README.md" <<'MD'
# devkit

- `hostApiVersion` accepts host API `1.2.0`
MD
git -C "$seed" add -A && git -C "$seed" commit -qm "seed"
# -b main matters: a bare repo whose HEAD names another branch clones without a
# checkout, and the script would then have no origin/main to branch from.
git -C "$work" init -q --bare -b main "$work/plugins.git"
git -C "$seed" remote add origin "$work/plugins.git"
git -C "$seed" push -q origin main

# --- gh stub ---------------------------------------------------------------
mkdir -p "$work/bin"
cat >"$work/bin/gh" <<STUB
#!/usr/bin/env bash
printf '%s\n' "\$*" >>"$work/gh.log"
case "\$1 \$2" in
  "repo clone")
    # gh repo clone <repo> <dir> -- --quiet, so the directory is the 4th argument.
    git clone -q "$work/plugins.git" "\$4"
    ;;
  "auth setup-git") exit 0 ;;
  "pr list") echo "\${STUB_PR_EXISTING:-0}" ;;
  "pr create") echo "https://example.invalid/pr/1" ;;
  "pr edit") exit 0 ;;
  *) exit 0 ;;
esac
STUB
chmod +x "$work/bin/gh"

run() { # run <bangzi-ref> <prev-ref> [token]; output in $work/out
  : >"$work/gh.log"
  (
    cd "$bangzi" || exit 99
    env PATH="$work/bin:$PATH" \
      PLUGINS_REPO=bangzi-dev/plugins \
      PLUGINS_WORK_DIR="$work/clone" \
      PLUGINS_SYNC_TOKEN="${3:-}" \
      SYNC_REF="${SYNC_REF:-}" \
      STUB_PR_EXISTING="${STUB_PR_EXISTING:-0}" \
      bash "$bangzi/.github/scripts/sync-plugins-host-api.sh" "$2" "$1"
  ) >"$work/out" 2>&1
  echo $?
}

check "an unchanged host API is a no-op" 0 "$(run v0.1.0 v0.1.0 token)"
check_contains "the no-op says why" "still 1.2.0" "$work/out"
check_lacks "an unchanged version never clones" "repo clone" "$work/gh.log"

check "a change without a token skips instead of failing" 0 "$(run v0.2.0 v0.1.0 "")"
check_contains "the skip names the missing secret" "PLUGINS_SYNC_TOKEN is not set" "$work/out"
check_lacks "a skipped run never clones" "repo clone" "$work/gh.log"

check "a downgrade is refused" 1 "$(run v0.1.0 v0.2.0 token)"
check_contains "the refusal says it is a downgrade" "refusing to sync a downgrade" "$work/out"
check_lacks "a downgrade never clones" "repo clone" "$work/gh.log"

# --- the real sync (1.2.0 -> 1.3.0, same major) ---------------------------
check "a change with a token syncs" 0 "$(run v0.2.0 v0.1.0 token)"
cloned="$work/clone"
check_contains "validate.js declares the new version" "const HOST_API_VERSION = '1.3.0';" "$cloned/devkit/validate.js"
# shellcheck disable=SC2016 # the backticks are markdown, not substitution
check_contains "the README line is updated" 'accepts host API `1.3.0`' "$cloned/devkit/README.md"
check_contains "a changelog entry is added" "## 1.3.0" "$cloned/devkit/CHANGELOG.md"
check_contains "the major-line note stays 1.x" "hostApiVersion 1.x" "$cloned/devkit/host.d.ts"

git -C "$work/plugins.git" branch --list "host-api-1.3.0" >"$work/branches"
check_contains "a fixed branch is pushed" "host-api-1.3.0" "$work/branches"
check_contains "a credential helper is configured" "x-access-token" "$cloned/.git/config"
# The helper stores "$PLUGINS_SYNC_TOKEN", not its value (the test token is
# literally "token"), so .git/config holds no credential.
check_lacks "the token value is not written into .git/config" "password=token" "$cloned/.git/config"
git -C "$work/plugins.git" log -1 --format=%s "host-api-1.3.0" >"$work/subject"
check_contains "the commit names the new version" "devkit: declare host API 1.3.0" "$work/subject"
check_contains "a pull request is opened" "pr create" "$work/gh.log"

# The ref the PR names comes from SYNC_REF when no current ref is given on the
# command line, which is how CI passes github.sha. A full sha becomes a link.
sha=$(git -C "$bangzi" rev-parse HEAD)
: >"$work/gh.log"
(
  cd "$bangzi" || exit 99
  env PATH="$work/bin:$PATH" PLUGINS_REPO=bangzi-dev/plugins \
    PLUGINS_WORK_DIR="$work/clone-sha" PLUGINS_SYNC_TOKEN=token SYNC_REF="$sha" \
    STUB_PR_EXISTING=0 bash "$bangzi/.github/scripts/sync-plugins-host-api.sh" v0.1.0
) >"$work/out" 2>&1
check "SYNC_REF stands in for the current ref" 0 "$?"
check_contains "the PR links the commit CI passed" "commit/$sha" "$work/gh.log"
check_contains "the link is a short sha" "[$(echo "$sha" | cut -c1-7)]" "$work/gh.log"
# shellcheck disable=SC2016 # the backticks are markdown, not substitution
check_contains "the PR says which versions moved" 'current: `2.0.0`' "$work/gh.log"

# --- re-running keeps one pull request ------------------------------------
STUB_PR_EXISTING=1
check "a re-run succeeds" 0 "$(run v0.2.0 v0.1.0 token)"
check_contains "a re-run edits the existing pull request" "pr edit" "$work/gh.log"
check_lacks "a re-run does not open another pull request" "pr create" "$work/gh.log"
STUB_PR_EXISTING=0

# --- a major bump also moves the declaration note -------------------------
git -C "$work" init -q --bare -b main "$work/plugins2.git"
git clone -q "$work/plugins.git" "$work/seed2"
git -C "$work/seed2" remote set-url origin "$work/plugins2.git"
# Re-run against a clone the script has not touched yet.
check "a major bump syncs" 0 "$(
  : >"$work/gh.log"
  (
    cd "$bangzi" || exit 99
    env PATH="$work/bin:$PATH" PLUGINS_REPO=bangzi-dev/plugins PLUGINS_WORK_DIR="$work/clone2" \
      PLUGINS_SYNC_TOKEN=token bash "$bangzi/.github/scripts/sync-plugins-host-api.sh" v0.2.0 v0.3.0
  ) >"$work/out" 2>&1
  echo $?
)"
check_contains "the major bump updates the declaration note" "hostApiVersion 2.x" "$work/clone2/devkit/host.d.ts"

# --- a renamed constant fails loudly --------------------------------------
broken="$work/broken-plugins"
git clone -q "$work/plugins.git" "$broken"
sed -i.bak 's/const HOST_API_VERSION/const RENAMED_VERSION/' "$broken/devkit/validate.js"
git -C "$broken" -c user.name=test -c user.email=test@example.invalid commit -qam "rename"
git -C "$broken" push -q origin main

rm -rf "$work/clone3"
check "a mirror the script cannot find fails" 1 "$(
  : >"$work/gh.log"
  (
    cd "$bangzi" || exit 99
    env PATH="$work/bin:$PATH" PLUGINS_REPO=bangzi-dev/plugins PLUGINS_WORK_DIR="$work/clone3" \
      PLUGINS_SYNC_TOKEN=token bash "$bangzi/.github/scripts/sync-plugins-host-api.sh" v0.1.0 v0.2.0
  ) >"$work/out" 2>&1
  echo $?
)"
check_contains "the failure names the file to fix" "devkit/validate.js" "$work/out"

if [ "$failures" -ne 0 ]; then
  echo "sync-plugins-host-api.test.sh: $failures case(s) failed"
  exit 1
fi
echo "sync-plugins-host-api.test.sh: all cases passed"
