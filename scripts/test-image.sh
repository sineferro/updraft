#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Has an image serve a plant as docs/guides/container.md says: read-only, with a certificate and a token. It needs docker or
# nerdctl, which CONTAINERS may name.
# Usage: scripts/test-image.sh IMAGE
set -euo pipefail
[[ $# == 1 ]] || { echo "usage: test-image.sh IMAGE" >&2; exit 2; }
cd "$(dirname "$0")/.."
[[ -z ${JSONDIR:-} ]] || { mkdir -p "$JSONDIR" && JSONDIR=$(cd "$JSONDIR" && pwd); }
# Where JSONDIR is set, the events of the tests go there too, as go test -json, for their times.
tests() {
  if [[ -z ${JSONDIR:-} ]]; then "${GO:-go}" test "$@"; return; fi
  "${GO:-go}" test -json "$@" | tee "$JSONDIR/test-image.json" | jq -j '.Output // empty'
}
containers=${CONTAINERS:-$(command -v docker || command -v nerdctl)}
UPDRAFT_CONTAINERS=$containers UPDRAFT_IMAGE=$1 tests -count=1 -run '^TestImage$' -v .
