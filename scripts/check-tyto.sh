#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Checks the tyto at DIR against the updraft that this script lies in: see check-downstream.sh.
# Usage: scripts/check-tyto.sh DIR.
set -euo pipefail
[[ $# == 1 ]] || { echo "usage: check-tyto.sh DIR" >&2; exit 2; }
exec "$(dirname "$0")/check-downstream.sh" tyto "$1"
