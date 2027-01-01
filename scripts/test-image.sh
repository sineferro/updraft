#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Has an image serve a plant as docs/guides/container.md says: read-only, with a certificate and a token. It needs docker or
# nerdctl, which CONTAINERS may name.
# Usage: scripts/test-image.sh IMAGE
set -euo pipefail
[[ $# == 1 ]] || { echo "usage: test-image.sh IMAGE" >&2; exit 2; }
cd "$(dirname "$0")/.."
containers=${CONTAINERS:-$(command -v docker || command -v nerdctl)}
UPDRAFT_CONTAINERS=$containers UPDRAFT_IMAGE=$1 "${GO:-go}" test -count=1 -run '^TestImage$' -v .
