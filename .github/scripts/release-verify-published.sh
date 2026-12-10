#!/usr/bin/env bash
# Verify what a release actually published, after GoReleaser finishes.
#
# The dry run proves the bytes GoReleaser built; it cannot prove the bytes
# it published are the same ones. This script is the other half: it pulls
# the published images back from the registry and downloads the published
# archives back from the GitHub release, then checks all of it says the
# releases's version. It is the `verify` job of release.yml and, with the
# docker/gh stubs in release-verify.test.sh, the thing CI tests.
#
# A failure names the artifact that failed, so a red run points at the
# image or archive to fix instead of a bare exit code.
#
# Inputs (environment):
#   RELEASE_TAG            tag that was published, e.g. v0.0.1
#   VERIFY_DOWNLOAD_DIR    where `gh release download` lands
#                          (default: <mktemp -d>)
#   VERIFY_IMAGE_SERVER    server image repo (default ghcr.io/bangzi-dev/bangzi)
#   VERIFY_IMAGE_PROBE     probe image repo (default .../bangzi-probe)
#   VERIFY_HEALTHCHECK_ATTEMPTS  exec tries before giving up (default 30,
#                     2s apart); tests lower it so a dead image fails fast
#   VERIFY_PULL_ATTEMPTS  docker pull tries (default 5, 5s apart) for
#                     registry propagation right after a publish
set -euo pipefail

tag=${RELEASE_TAG:?RELEASE_TAG is required}
version=${tag#v}
server_image=${VERIFY_IMAGE_SERVER:-ghcr.io/bangzi-dev/bangzi}
probe_image=${VERIFY_IMAGE_PROBE:-ghcr.io/bangzi-dev/bangzi-probe}
download_dir=${VERIFY_DOWNLOAD_DIR:-}

fail() {
  echo "verify: FAILED -- $*" >&2
  exit 1
}

# sha256sum is GNU coreutils on the Linux runner but not stock macOS, where
# the tests run; shasum -a 256 speaks the same format.
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum_cmd() { sha256sum "$@"; }
else
  sha256sum_cmd() { shasum -a 256 "$@"; }
fi

# --- images -------------------------------------------------------------------
for image in "$server_image" "$probe_image"; do
  echo "verify: pulling $image:$tag"
  # The job starts seconds after the publish, and a registry can answer
  # 404/manifest-unknown for a tag it has not finished propagating. Retry a
  # few times before calling it a failure; STUB_PULL_FAILS stays sticky so
  # the test still proves a genuinely broken pull fails.
  pulled=""
  for attempt in $(seq 1 "${VERIFY_PULL_ATTEMPTS:-5}"); do
    if docker pull "$image:$tag" >/dev/null 2>&1; then
      pulled=1
      break
    fi
    if [ "${VERIFY_PULL_ATTEMPTS:-5}" != 1 ]; then
      echo "verify: pull attempt $attempt for $image:$tag failed; retrying"
      sleep 5
    fi
  done
  [ -n "$pulled" ] || fail "cannot pull $image:$tag"
done

server_version=$(docker run --rm "$server_image:$tag" version | head -1)
[ "$server_version" = "bangzi $version" ] \
  || fail "server image $server_image:$tag reports '$server_version', want 'bangzi $version'"

probe_version=$(docker run --rm "$probe_image:$tag" version | head -1)
[ "$probe_version" = "bangzi-probe $version" ] \
  || fail "probe image $probe_image:$tag reports '$probe_version', want 'bangzi-probe $version'"

# The version output only proves the binary starts; the healthcheck proves
# the image as shipped serves. healthcheck() probes the server inside the
# same container, so run it detached and exec in -- the Makefile's `make
# image` does the same against a locally built image.
container="bangzi-verify-$$"
cleanup() { docker rm -f "$container" >/dev/null 2>&1 || true; }
trap cleanup EXIT
docker run -d --name "$container" "$server_image:$tag" >/dev/null \
  || fail "server image $server_image:$tag did not start"

healthy=""
for _ in $(seq 1 "${VERIFY_HEALTHCHECK_ATTEMPTS:-30}"); do
  if docker exec "$container" /bangzi healthcheck >/dev/null 2>&1; then
    healthy=1
    break
  fi
  sleep 2
done
[ -n "$healthy" ] || fail "server image $server_image:$tag never answered /bangzi healthcheck"
echo "verify: server image $server_image:$tag is healthy"

# --- archives -----------------------------------------------------------------
if [ -z "$download_dir" ]; then
  download_dir=$(mktemp -d)
fi
mkdir -p "$download_dir"

echo "verify: downloading the $tag release assets"
gh release download "$tag" --dir "$download_dir" \
  --pattern "*_linux_amd64.tar.gz" --pattern checksums.txt \
  || fail "cannot download the $tag release assets"

cd "$download_dir"

# Only the downloaded entries are checked: checksums.txt also lists the
# darwin/windows archives, which are not downloaded here.
grep "_linux_amd64\.tar\.gz$" checksums.txt | sha256sum_cmd -c - >/dev/null \
  || fail "checksum mismatch in the downloaded $tag archives"

for name in "bangzi_${version}_linux_amd64.tar.gz" "bangzi-probe_${version}_linux_amd64.tar.gz"; do
  [ -f "$name" ] || fail "downloaded release is missing $name"
done

verify_archive() { # verify_archive <archive> <binary> <want-line>
  local extract_dir
  extract_dir=$(mktemp -d)
  tar xzf "$1" -C "$extract_dir"
  local got
  got=$("$extract_dir/$2" version | head -1)
  rm -rf "$extract_dir"
  [ "$got" = "$3" ] || fail "archive $1: $2 reports '$got', want '$3'"
}

verify_archive "bangzi_${version}_linux_amd64.tar.gz" bangzi "bangzi $version"
verify_archive "bangzi-probe_${version}_linux_amd64.tar.gz" bangzi-probe "bangzi-probe $version"

echo "verify: published images and archives for $tag all check out"
