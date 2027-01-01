#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Checks the parliament at DIR against the updraft that this script lies in: see check-downstream.sh.
# Usage: scripts/check-parliament.sh DIR.
set -euo pipefail
[[ $# == 1 ]] || { echo "usage: check-parliament.sh DIR" >&2; exit 2; }
exec "$(dirname "$0")/check-downstream.sh" parliament "$1"
