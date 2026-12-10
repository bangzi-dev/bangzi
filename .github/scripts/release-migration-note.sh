#!/usr/bin/env bash
# Print the release-notes line about SQLite migrations for one tag.
#
# GoReleaser templates cannot diff git history, so release.yml runs this
# before publishing and hands the result to the goreleaser `release.footer`
# template through the environment. The note answers the operator's first
# rollback question -- does this release migrate my database? -- from the
# diff between this tag and the previous one, instead of from memory.
#
# Usage: release-migration-note.sh <tag>
# The tag must be resolvable locally (actions/checkout with fetch-depth: 0
# carries every tag). The previous tag is the nearest one reachable from
# the tag's parent commit.
set -euo pipefail

tag=${1:?usage: release-migration-note.sh <tag>}

if ! git rev-parse --verify --quiet "$tag^{commit}" >/dev/null; then
  echo "release-migration-note: tag $tag is not resolvable in this checkout" >&2
  exit 1
fi

previous=$(git describe --tags --abbrev=0 "$tag^" 2>/dev/null || true)

if [ -z "$previous" ]; then
  echo "This is the first release; it creates a fresh database, so there is no migration to roll back from."
  exit 0
fi

# Added migration files only: a modified or deleted migration never runs
# against an existing database (migrations are applied once, in order), so
# only additions change what an upgrade does to stored data.
added=$(git diff --name-only --diff-filter=A "$previous" "$tag" -- internal/db/migrations/)

if [ -n "$added" ]; then
  echo "This release carries a new SQLite migration:"
  echo
  # Indent as markdown list items without needing sed portability tricks.
  printf '%s\n' "$added" | while IFS= read -r file; do
    echo "- $file"
  done
  echo
  echo "An older binary opening a migrated database is not verified to work; back up the data directory before upgrading."
else
  echo "This release has no new SQLite migration since $previous."
fi
