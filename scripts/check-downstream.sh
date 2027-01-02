#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Builds and vets the project NAME at DIR on the updraft that this script lies in, by a workspace outside of both, and runs the
# tests of its packages that import updraft, so that a change here that breaks it shows here. A package none of whose tests ran,
# as each was skipped, fails: it would show nothing.
# Usage: scripts/check-downstream.sh NAME DIR. It needs jq.
set -euo pipefail
shopt -s inherit_errexit
[[ $# == 2 ]] || { echo "usage: check-downstream.sh NAME DIR" >&2; exit 2; }
updraft=$(cd "$(dirname "$0")/.." && pwd -P)
[[ -z ${JSONDIR:-} ]] || { mkdir -p "$JSONDIR" && JSONDIR=$(cd "$JSONDIR" && pwd); }
cd "$2"
[[ $(GOWORK=off go list -m) == "github.com/sineferro/$1" ]] ||
  { echo "check-downstream.sh: $2 is no $1" >&2; exit 2; }

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=$work/go.work
(cd "$work" && go work init "$updraft" "$OLDPWD")
go build ./...
go vet ./...
packages=$(go list -f '{{.ImportPath}} {{join .Imports " "}} {{join .TestImports " "}} {{join .XTestImports " "}}' ./... |
  awk '/ github\.com\/sineferro\/updraft\// { print $1 }')
[[ -n $packages ]] || { echo "check-downstream.sh: nothing in $1 imports updraft" >&2; exit 1; }
# shellcheck disable=SC2086 # one word for each package
go test -count=1 -timeout 10m -json $packages > "$work/ran" || failed=$?
[[ -z ${JSONDIR:-} ]] || cp "$work/ran" "$JSONDIR/$1.json"
jq -j '.Output // empty' "$work/ran" | grep -v -e '^=== ' -e '^ *--- PASS' -e '^PASS$' || true
[[ -z ${failed-} ]] || exit "$failed"
idle=$(jq -rs --arg all "$packages" '
  ($all | split("\n")) - (map(select(.Action == "pass" and .Test != null) | .Package) | unique) | .[]' "$work/ran")
[[ -z $idle ]] || { echo "check-downstream.sh: no test ran in $idle" >&2; exit 1; }
