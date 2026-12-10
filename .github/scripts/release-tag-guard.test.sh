#!/usr/bin/env bash
# Tests for release-tag-guard.sh: builds a throwaway repo whose main and a
# feature branch diverge, stubs `gh`, and checks every guard decision.
# Run in CI by the "Release verification" job; run locally the same way.
set -uo pipefail # no -e: cases assert on failures

here=$(cd "$(dirname "$0")" && pwd)
guard="$here/release-tag-guard.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

check() { # check <name> <want-exit> <got-exit>
  if [ "$2" = "$3" ]; then
    echo "ok   $1"
  else
    echo "FAIL $1: want exit $2, got $3"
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

mkdir -p "$work/repo" "$work/stubbin"
repo="$work/repo"
git -C "$repo" init -q -b main
git -C "$repo" config user.email test@example.invalid
git -C "$repo" config user.name test
echo a >"$repo/f"
git -C "$repo" add .
git -C "$repo" commit -qm main1
git -C "$repo" tag v0.1.0
main_sha=$(git -C "$repo" rev-parse HEAD)

git -C "$repo" checkout -q -b feature
echo b >>"$repo/f"
git -C "$repo" commit -qam feature1
git -C "$repo" tag v0.2.0
feature_sha=$(git -C "$repo" rev-parse HEAD)

git -C "$repo" checkout -q main
echo c >>"$repo/f"
git -C "$repo" commit -qam main2
main_tip=$(git -C "$repo" rev-parse HEAD)

cat >"$work/stubbin/gh" <<'EOF'
#!/usr/bin/env bash
# Only `gh release view` is stubbed: it succeeds iff STUB_RELEASE_EXISTS=1.
if [ "${1:-}" = release ] && [ "${2:-}" = view ] && [ "${STUB_RELEASE_EXISTS:-0}" = 1 ]; then
  exit 0
fi
exit 1
EOF
chmod +x "$work/stubbin/gh"

run_guard() { # run_guard <tag> <event> <sha>; exit code echoed, output in $work/out
  (
    cd "$repo" || exit 99
    env PATH="$work/stubbin:$PATH" \
      STUB_RELEASE_EXISTS="${STUB_RELEASE_EXISTS:-0}" \
      RELEASE_TAG="$1" RELEASE_EVENT="$2" RELEASE_SHA="$3" RELEASE_MAIN_REF=main \
      bash "$guard" >"$work/out" 2>&1
  )
  echo $?
}

STUB_RELEASE_EXISTS=1
check "dispatch skips even with the release already published" 0 "$(run_guard v0.2.0 workflow_dispatch "$feature_sha")"

STUB_RELEASE_EXISTS=0
check "push of a tag on main passes" 0 "$(run_guard v0.1.0 push "$main_sha")"
check "push of main's tip passes" 0 "$(run_guard v0.1.0 push "$main_tip")"
check "push of a tag cut from a feature branch fails" 1 "$(run_guard v0.2.0 push "$feature_sha")"
check_contains "feature-branch failure names the rule" "not an ancestor of main"

STUB_RELEASE_EXISTS=1
check "re-push of an already-released tag fails" 1 "$(run_guard v0.1.0 push "$main_sha")"
check_contains "re-push failure names the existing release" "already exists"

STUB_RELEASE_EXISTS=0
check "an unknown event fails closed" 1 "$(run_guard v0.1.0 pull_request "$main_sha")"

if [ "$failures" -ne 0 ]; then
  echo "release-tag-guard.test.sh: $failures case(s) failed"
  exit 1
fi
echo "release-tag-guard.test.sh: all cases passed"
