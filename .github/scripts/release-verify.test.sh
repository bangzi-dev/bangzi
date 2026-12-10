#!/usr/bin/env bash
# Tests for release-verify-published.sh: stub `docker` and `gh` so the exact
# script the verify job runs executes against a fixture dist and a canned
# image. Also drives the existing fixture test for the dry-run step.
# Run in CI by the "Release verification" job.
set -uo pipefail

here=$(cd "$(dirname "$0")" && pwd)
repo_root=$(cd "$here/../.." && pwd)
verify="$here/release-verify-published.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

check() { # check <name> <want-exit> <got-exit>
  if [ "$2" = "$3" ]; then
    echo "ok   $1"
  else
    echo "FAIL $1: want exit $2, got $3 -- output: $(cat "$work/out")"
    failures=$((failures + 1))
  fi
}

expect() { # expect <name> <want-exit> <cmd...> ; output in $work/out
  local name=$1 want=$2
  shift 2
  "$@" >"$work/out" 2>&1
  check "$name" "$want" "$?"
}

# --- fixture dist (the dry-run shape) + download dir ------------------------
bash "$here/release-verify-fixture.sh" "$work/fixture" >/dev/null || {
  echo "FAIL fixture build failed"
  exit 1
}
mkdir -p "$work/download" "$work/stubbin"
STUB_VERSION=0.0.1

# --- stub docker: records calls, answers `run ... version|healthcheck` -----
cat >"$work/stubbin/docker" <<EOF
#!/usr/bin/env bash
echo "\$*" >>"$work/docker-calls.log"
case "\$1" in
  pull) [ "\${STUB_PULL_FAILS:-0}" = 1 ] && exit 1; exit 0 ;;
  exec) exit "\${STUB_HEALTHCHECK_EXIT:-0}" ;;
  rm) exit 0 ;;
  run)
    detached=0
    for a in "\$@"; do [ "\$a" = -d ] && detached=1; done
    [ "\$detached" = 1 ] && { echo fake-container-id; exit 0; }
    for a in "\$@"; do
      case "\$a" in
        *bangzi-probe*) echo "bangzi-probe \${STUB_PROBE_VERSION:-$STUB_VERSION}"; exit 0 ;;
        *bangzi*) echo "bangzi \${STUB_SERVER_VERSION:-$STUB_VERSION}"; exit 0 ;;
      esac
    done
    exit 0 ;;
esac
exit 0
EOF
chmod +x "$work/stubbin/docker"

# --- stub gh: `gh release download` copies the fixture assets ---------------
cat >"$work/stubbin/gh" <<EOF
#!/usr/bin/env bash
if [ "\${1:-}" = release ] && [ "\${2:-}" = download ]; then
  out=""
  prev=""
  for a in "\$@"; do
    [ "\$prev" = --dir ] && out="\$a"
    prev="\$a"
  done
  mkdir -p "\$out"
  cp "$work"/fixture/dist/*_linux_amd64.tar.gz "$work"/fixture/dist/checksums.txt "\$out/"
  exit 0
fi
exit 1
EOF
chmod +x "$work/stubbin/gh"

run_verify() {
  local version=$1
  # No inner redirection/`echo $?`: expect() owns the output file and the
  # exit code must be this function's own, or every case reads as success.
  (
    cd "$repo_root" || exit 99
    env PATH="$work/stubbin:$PATH" \
      STUB_SERVER_VERSION="${STUB_SERVER_VERSION:-}" \
      STUB_PROBE_VERSION="${STUB_PROBE_VERSION:-}" \
      STUB_HEALTHCHECK_EXIT="${STUB_HEALTHCHECK_EXIT:-}" \
      STUB_PULL_FAILS="${STUB_PULL_FAILS:-}" \
      VERIFY_PULL_ATTEMPTS=1 \
      RELEASE_TAG="v$version" \
      VERIFY_DOWNLOAD_DIR="$work/download" \
      VERIFY_IMAGE_SERVER="${STUB_IMAGE_SERVER:-ghcr.io/bangzi-dev/bangzi}" \
      VERIFY_IMAGE_PROBE="${STUB_IMAGE_PROBE:-ghcr.io/bangzi-dev/bangzi-probe}" \
      VERIFY_HEALTHCHECK_ATTEMPTS=2 \
      bash "$verify"
  )
}

expect "happy path: published images + archives verify" 0 run_verify 0.0.1

STUB_SERVER_VERSION=0.0.2
expect "server image reporting the wrong version fails" 1 run_verify 0.0.1
unset STUB_SERVER_VERSION

STUB_PROBE_VERSION=9.9.9
expect "probe image reporting the wrong version fails" 1 run_verify 0.0.1
unset STUB_PROBE_VERSION

STUB_HEALTHCHECK_EXIT=1
expect "server image failing its healthcheck fails" 1 run_verify 0.0.1
unset STUB_HEALTHCHECK_EXIT

STUB_PULL_FAILS=1
expect "an image that cannot be pulled fails" 1 run_verify 0.0.1
unset STUB_PULL_FAILS

# Corrupt one downloaded archive: sha256sum -c must catch it. Corrupt only
# the copy the stub `gh` hands out via a dedicated fixture, so the dry-run
# fixture below stays pristine.
cp -R "$work/fixture" "$work/fixture-corrupt"
printf 'x' >>"$work/fixture-corrupt/dist/bangzi_0.0.1_linux_amd64.tar.gz"
sed -i.bak "s|fixture/dist|fixture-corrupt/dist|g" "$work/stubbin/gh"
rm -rf "$work/download"
mkdir -p "$work/download"
expect "a tampered archive fails the checksum" 1 run_verify 0.0.1
sed -i.bak "s|fixture-corrupt/dist|fixture/dist|g" "$work/stubbin/gh"

# --- the dry-run step still verifies its fixture (regression) ---------------
expect "dry-run verification accepts the fixture dist" 0 bash -c "
  cd '$work/fixture' && RELEASE_TAG=v0.0.1 bash -c \"
    version=\\\${RELEASE_TAG#v}
    cd dist
    sha256sum -c checksums.txt >/dev/null
  \""

if [ "$failures" -ne 0 ]; then
  echo "release-verify.test.sh: $failures case(s) failed"
  exit 1
fi
echo "release-verify.test.sh: all cases passed"
