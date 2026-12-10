#!/usr/bin/env bash
# Builds a release-shaped dist/ out of stand-in binaries, so the verification
# step in release.yml can be run in CI without cutting a tag. That step only asks
# each binary for its version, so a two-line script stands in for the real thing.
#
# The archive names mirror .goreleaser.yaml's name_template and the targets its
# builds:goos/goarch/ignore produce. They move together with the workflow step,
# which is the point: if one changes alone, the check below fails instead of the
# next release.
set -euo pipefail

root=${1:?usage: release-verify-fixture.sh <dir>}
version=${VERSION:-0.0.1}
dist="$root/dist"
stage="$root/stage"

rm -rf "$root"
mkdir -p "$dist" "$stage"

# tar member names have to be exactly what `tar xzf` leaves behind, so each
# binary is staged in its own directory.
make_binary() {
  local name=$1 label=$2
  printf '#!/bin/sh\necho "%s %s"\n' "$label" "$version" > "$stage/$name"
  chmod +x "$stage/$name"
}

tar_archive() {
  local name=$1 os_arch=$2 library=$3
  tar czf "$dist/${name}_${version}_${os_arch}.tar.gz" -C "$stage" "$library"
}

make_binary bangzi bangzi
tar_archive bangzi linux_amd64 bangzi
for os_arch in linux_arm64 darwin_amd64 darwin_arm64; do
  tar_archive bangzi "$os_arch" bangzi
done

make_binary bangzi-probe bangzi-probe
tar_archive bangzi-probe linux_amd64 bangzi-probe
for os_arch in linux_arm64 darwin_amd64 darwin_arm64; do
  tar_archive bangzi-probe "$os_arch" bangzi-probe
done

# The windows archives cannot be executed by the step, only listed.
exe="$root/windows"
mkdir -p "$exe"
cp "$stage/bangzi" "$exe/bangzi.exe"
cp "$stage/bangzi-probe" "$exe/bangzi-probe.exe"
(cd "$exe" && zip --quiet "$dist/bangzi_${version}_windows_amd64.zip" bangzi.exe)
(cd "$exe" && zip --quiet "$dist/bangzi-probe_${version}_windows_amd64.zip" bangzi-probe.exe)

(cd "$dist" && sha256sum ./*.tar.gz ./*.zip | sed 's|\./||' > checksums.txt)

echo "built $(find "$dist" -type f | wc -l | tr -d ' ') files under $dist"
