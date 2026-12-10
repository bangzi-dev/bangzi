#!/usr/bin/env bash
# Gate a release tag before anything builds.
#
# Cut tags from a commit whose main run went green used to be a comment, not
# a gate: a tag could be cut from any branch, and re-pushing an existing tag
# name would collide with the published release halfway through.
#
# Decisions:
#   workflow_dispatch  always allowed. Dispatch is the documented retry path
#                      for an already-published tag whose publish died
#                      halfway, so it must be able to re-run the same commit.
#   push               the tagged commit must be an ancestor of main, and no
#                      GitHub release may exist for the tag yet.
#   anything else      refused (fail closed): a new trigger should not get a
#                      silently ungated release path.
#
# Inputs (environment):
#   RELEASE_TAG       tag being released, e.g. v0.0.1
#   RELEASE_EVENT     github.event_name of the run
#   RELEASE_SHA       commit being released
#   RELEASE_MAIN_REF  ref to test ancestry against (default origin/main;
#                     fetched when missing)
set -euo pipefail

tag=${RELEASE_TAG:?RELEASE_TAG is required}
event=${RELEASE_EVENT:?RELEASE_EVENT is required}
sha=${RELEASE_SHA:?RELEASE_SHA is required}
main_ref=${RELEASE_MAIN_REF:-origin/main}

case "$event" in
  workflow_dispatch)
    echo "tag guard: dispatch for $tag on $sha -- retry path, checks skipped"
    exit 0
    ;;
  push)
    ;;
  *)
    echo "tag guard: refusing to release $tag from event '$event'" >&2
    exit 1
    ;;
esac

if ! git rev-parse --verify --quiet "$main_ref^{commit}" >/dev/null; then
  # Single-ref checkouts (actions/checkout) may not carry origin/main even at
  # full depth. The checkout runs with persist-credentials: false, so this
  # fetch is anonymous, which is all a public read needs.
  git fetch --no-tags origin main
fi

if ! git merge-base --is-ancestor "$sha" "$main_ref"; then
  echo "tag guard: $tag ($sha) is not an ancestor of ${main_ref#origin/}" >&2
  echo "tag guard: cut the tag from main instead" >&2
  exit 1
fi

if gh release view "$tag" >/dev/null 2>&1; then
  echo "tag guard: a release for $tag already exists; refusing a re-pushed tag" >&2
  exit 1
fi

echo "tag guard: $tag on $sha is an ancestor of ${main_ref#origin/} with no published release"
