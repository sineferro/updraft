#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Builds the image of a release from the release's own programs. Without REPOSITORY it checks it: its programs are those, byte by
# byte, and it serves a plant. With REPOSITORY it pushes it, as REPOSITORY:VERSION, and prints the digest. release.yml has checked
# it by then, and nothing in it is from elsewhere, so it is not tried again.
# Usage: scripts/release-image.sh VERSION PROGRAMS [REPOSITORY], as v0.1.0 local/dist ghcr.io/sineferro/updraft, where PROGRAMS
# has updraft-linux-amd64, updraft-linux-arm64 and LICENSES.txt of the release.
# It needs Linux on amd64, and docker with a buildx builder that can build for two architectures at once, and to push a login to
# the registry.
set -euo pipefail
shopt -s inherit_errexit
version=$1 programs=$(realpath "$2") repository=${3:-}
cd "$(dirname "$0")/.."
url=https://github.com/sineferro/updraft
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# They take the place of the stage programs of the Dockerfile, which would compile others.
mkdir "$work/programs"
install -m 0644 "$programs/LICENSES.txt" "$work/programs/LICENSES.txt"
for arch in amd64 arm64; do
  install -m 0755 "$programs/updraft-linux-$arch" "$work/programs/updraft-linux-$arch"
done

build() { # build ARGUMENTS...: each time the same image, from the builder's cache after the first
  docker buildx build --provenance=false --build-context "programs=$work/programs" \
    --label "org.opencontainers.image.title=updraft" \
    --label "org.opencontainers.image.licenses=Apache-2.0" \
    --label "org.opencontainers.image.source=$url" \
    --label "org.opencontainers.image.version=$version" \
    --label "org.opencontainers.image.revision=$(git rev-parse HEAD)" \
    --label "org.opencontainers.image.created=$(TZ=UTC git log -1 --date=format-local:%Y-%m-%dT%H:%M:%SZ --format=%cd)" \
    --label "org.opencontainers.image.documentation=$url/blob/$version/docs/guides/container.md" \
    "$@" . >&2
}
both=(--platform "linux/amd64,linux/arm64")

# Not by version.sh: that would say -dirty here too, were the source so.
want=$version-$(git rev-parse HEAD | cut -c1-7)
# A tag that was moved after the release has another source than the programs.
said=$("$work/programs/updraft-linux-amd64" version)
[[ $said == "$want" ]] || { echo "release-image.sh: the programs say that they are $said, and not $want" >&2; exit 1; }

if [[ -n $repository ]]; then
  build "${both[@]}" --tag "$repository:$version" --push --metadata-file "$work/pushed.json"
  jq -er '."containerimage.digest"' "$work/pushed.json"
  exit
fi
build "${both[@]}" --output "type=local,dest=$work/image"
for arch in amd64 arm64; do cmp "$work/image/linux_$arch/usr/bin/updraft" "$work/programs/updraft-linux-$arch" >&2; done
build --load --tag "updraft:$version"
said=$(docker run --rm "updraft:$version" version)
[[ $said == "$want" ]] || { echo "release-image.sh: the image says that it is $said" >&2; exit 1; }
CONTAINERS=docker scripts/test-image.sh "updraft:$version" >&2
