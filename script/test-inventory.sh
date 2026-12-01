#!/usr/bin/env bash
set -euo pipefail

mode=${1:---check}
if [[ $# -gt 1 || ( "$mode" != --check && "$mode" != --write ) ]]; then
  echo "usage: bash script/test-inventory.sh [--check|--write]" >&2
  exit 2
fi

cd "$(git rev-parse --show-toplevel)"
inventory=docs/test-inventory.csv
work=$(mktemp -d docs/.test-inventory.XXXXXXXX)
trap 'rm -rf "$work"' EXIT

if ! go test -race -count=1 -json ./... >"$work/go-test.json"; then
  cat "$work/go-test.json" >&2
  exit 1
fi
go run script/test-inventory.go <"$work/go-test.json" >"$work/test-inventory.csv"

if [[ "$mode" == --write ]]; then
  mv "$work/test-inventory.csv" "$inventory"
elif ! diff -u -L "$inventory" -L "generated $inventory" "$inventory" "$work/test-inventory.csv"; then
  echo "Regenerate the inventory with bash script/test-inventory.sh --write" >&2
  exit 1
fi
