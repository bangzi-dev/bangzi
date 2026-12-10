#!/usr/bin/env bash
# Open (or update) a pull request in bangzi-dev/plugins when this host's plugin
# API version changes.
#
# internal/plugin/manifest/manifest.go declares HostAPIVersion, and that constant
# is the plugin contract. The plugins repository mirrors it by hand -- in
# devkit/validate.js, in the note at the top of devkit/host.d.ts, and in
# devkit/README.md -- so a host API change ships and the devkit keeps describing
# the previous contract. This script makes that mirroring mechanical.
#
# Idempotent by design: a fixed branch name per version, force-pushed, and the
# pull request is looked up before one is opened, so a re-run updates the same
# PR instead of opening another. It never pushes to main, because main is
# protected there and a bot that can push to main is a bot that can ship.
#
# Inputs (environment):
#   PLUGINS_SYNC_TOKEN  fine-grained PAT: contents:write + pull-requests:write on
#                       bangzi-dev/plugins. Absent means the job skips with a
#                       message rather than failing.
#   PLUGINS_REPO        owner/name to sync (default bangzi-dev/plugins)
#   PLUGINS_WORK_DIR    where to clone (default: a fresh temp directory)
#   SYNC_REF            the commit being synced, used when no current ref is
#                       given on the command line. CI passes github.sha so the
#                       pull request names a commit instead of "HEAD".
# Usage: sync-plugins-host-api.sh [previous-ref [current-ref]]
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
cd "$root"

manifest_path=internal/plugin/manifest/manifest.go
repo=${PLUGINS_REPO:-bangzi-dev/plugins}
base_branch=${PLUGINS_BASE_BRANCH:-main}

current_ref=${2:-${SYNC_REF:-HEAD}}
previous_ref=${1:-$(git describe --tags --abbrev=0 "${current_ref}^" 2>/dev/null || true)}
if [ -z "$previous_ref" ]; then
  echo "sync-plugins-host-api: no previous tag; nothing to compare against"
  exit 0
fi

read_version() { # read_version <ref>
  git show "$1:$manifest_path" 2>/dev/null |
    sed -n 's/^[[:space:]]*HostAPIVersion = "\([0-9][0-9.]*\)".*/\1/p' | head -1
}

previous=$(read_version "$previous_ref")
current=$(read_version "$current_ref")
if [ -z "$previous" ] || [ -z "$current" ]; then
  echo "sync-plugins-host-api: could not read HostAPIVersion from $previous_ref or $current_ref" >&2
  exit 1
fi

if [ "$previous" = "$current" ]; then
  echo "sync-plugins-host-api: host API is still $current; nothing to sync"
  exit 0
fi

echo "sync-plugins-host-api: host API moved $previous -> $current"

# The contract only moves forward. A revert that lands on main before anyone
# notices would otherwise open a pull request that downgrades the devkit, which
# is worse than the drift this workflow exists to fix -- so it fails instead of
# syncing backwards.
if ! python3 - "$previous" "$current" <<'PY'
import sys


def parts(version):
    return tuple(int(part) for part in version.split("."))


sys.exit(0 if parts(sys.argv[2]) > parts(sys.argv[1]) else 1)
PY
then
  echo "sync-plugins-host-api: $current is not newer than $previous; refusing to sync a downgrade" >&2
  echo "sync-plugins-host-api: if the change was reverted, revert it in the plugins repository by hand" >&2
  exit 1
fi

if [ -z "${PLUGINS_SYNC_TOKEN:-}" ]; then
  echo "sync-plugins-host-api: PLUGINS_SYNC_TOKEN is not set, so no pull request was opened."
  echo "sync-plugins-host-api: create the secret (contents:write and pull-requests:write on $repo) and dispatch this workflow."
  exit 0
fi

work=${PLUGINS_WORK_DIR:-$(mktemp -d)}
if [ ! -d "$work/.git" ]; then
  rm -rf "$work"
  GH_TOKEN=$PLUGINS_SYNC_TOKEN gh repo clone "$repo" "$work" -- --quiet
fi

cd "$work"
# The push needs credentials, and `gh auth setup-git` is not enough here: it
# configures the helper for a *logged-in* account, and an Actions runner has
# none -- GH_TOKEN makes gh work, but git's helper has nothing to read. This
# local helper answers git from the environment instead. It is written as a
# reference to $PLUGINS_SYNC_TOKEN, not as its value, so the token never lands
# in .git/config; and the clone URL stayed clean because gh did the clone.
# shellcheck disable=SC2016 # the single quotes are the point: git stores the
# reference and expands it from the environment when the helper runs.
git config --local credential.helper \
  '!f() { echo username=x-access-token; echo "password=$PLUGINS_SYNC_TOKEN"; }; f'

branch="host-api-$current"
git checkout -q -B "$branch" "origin/$base_branch"

# The three places the version is mirrored. Each edit is written to say what it
# found when it finds nothing, so a renamed constant fails this job loudly
# instead of silently syncing two of three files.
major=${current%%.*}

python3 - "$current" "$major" <<'PY'
import pathlib
import re
import sys

version, major = sys.argv[1], sys.argv[2]
changed, missing = [], []


def rewrite(path, pattern, replacement, label):
    file = pathlib.Path(path)
    if not file.exists():
        missing.append(f"{path} (missing)")
        return
    text = file.read_text()
    # Only the specific line is touched: a blanket replace would rewrite the
    # changelog entries that describe older versions.
    new, count = re.subn(pattern, replacement, text, count=1, flags=re.MULTILINE)
    if count == 0:
        missing.append(label)
        return
    if new != text:
        file.write_text(new)
        changed.append(label)


rewrite(
    "devkit/validate.js",
    r"^const HOST_API_VERSION = '[^']*';$",
    f"const HOST_API_VERSION = '{version}';",
    "devkit/validate.js HOST_API_VERSION",
)
# The declaration file only states the major line, so it is rewritten only when
# the major line moves; a 1.2 -> 1.3 bump leaves "1.x" correct.
rewrite(
    "devkit/host.d.ts",
    r"^// Type declarations for the Bangzi plugin host API \(hostApiVersion [0-9]+\.x\)\.",
    f"// Type declarations for the Bangzi plugin host API (hostApiVersion {major}.x).",
    "devkit/host.d.ts range note",
)
rewrite(
    "devkit/README.md",
    r"^- `hostApiVersion` accepts host API `[^`]*`$",
    f"- `hostApiVersion` accepts host API `{version}`",
    "devkit/README.md accepted host API",
)

changelog = pathlib.Path("devkit/CHANGELOG.md")
entry = f"## {version}\n\n- Declares host API {version}, mirrored from bangzi's manifest.HostAPIVersion.\n"
if changelog.exists():
    text = changelog.read_text()
    if f"## {version}" in text:
        changelog.write_text(text)  # already recorded; a re-run must be a no-op
    else:
        changelog.write_text(entry + "\n" + text)
        changed.append("devkit/CHANGELOG.md")
else:
    changelog.write_text("# Changelog\n\n" + entry)
    changed.append("devkit/CHANGELOG.md")

if missing:
    print("sync-plugins-host-api: these mirrors were not found, so the sync is incomplete:", file=sys.stderr)
    for label in missing:
        print(f"  - {label}", file=sys.stderr)
    print("sync-plugins-host-api: update this script, it is out of date with the plugins repository", file=sys.stderr)
    sys.exit(1)

print("sync-plugins-host-api: updated " + (", ".join(changed) if changed else "nothing (already current)"))
PY

if git diff --quiet; then
  echo "sync-plugins-host-api: the working tree already matches $current; no commit needed"
else
  git add -A devkit
  git -c user.name=bangzi-bot -c user.email=noreply@github.com commit -q \
    -m "devkit: declare host API $current" \
    -m "Mirrors bangzi's manifest.HostAPIVersion, which moved from $previous to $current in ${current_ref}."
fi

# Force-push the fixed branch: a second release in the same major line updates
# the same pull request rather than opening another one beside it.
git push -q --force origin "HEAD:refs/heads/$branch"

# A full sha is worth linking: it is the commit a reader would otherwise have to
# paste somewhere. Anything else (a tag, a branch, "HEAD") stays plain text.
if [[ "$current_ref" =~ ^[0-9a-f]{40}$ ]]; then
  ref_text="[${current_ref:0:7}](https://github.com/bangzi-dev/bangzi/commit/$current_ref)"
else
  ref_text="\`$current_ref\`"
fi

# shellcheck disable=SC2016 # the backticks are markdown, not command substitution
body=$(printf 'Mirrors the host API version declared by `internal/plugin/manifest/manifest.go` in bangzi.\n\n- previous: `%s`\n- current: `%s`\n- bangzi commit: %s\n\nThe devkit is the machine-readable half of the plugin contract; this pull request keeps it describing the contract the host actually implements.\n' "$previous" "$current" "$ref_text")

existing=$(GH_TOKEN=$PLUGINS_SYNC_TOKEN gh pr list --repo "$repo" --head "$branch" --state open --json number --jq 'length')
if [ "$existing" -gt 0 ]; then
  GH_TOKEN=$PLUGINS_SYNC_TOKEN gh pr edit "$branch" --repo "$repo" --title "devkit: declare host API $current" --body "$body"
  echo "sync-plugins-host-api: updated the open pull request for $branch"
else
  GH_TOKEN=$PLUGINS_SYNC_TOKEN gh pr create --repo "$repo" --head "$branch" --base "$base_branch" \
    --title "devkit: declare host API $current" --body "$body"
  echo "sync-plugins-host-api: opened a pull request for $branch"
fi
