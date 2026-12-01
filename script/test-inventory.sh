#!/usr/bin/env bash
set -euo pipefail

mode=${1:---check}
if [[ $# -gt 1 || ( "$mode" != --check && "$mode" != --write ) ]]; then
  echo "usage: bash script/test-inventory.sh [--check|--write]" >&2
  exit 2
fi

cd "$(git rev-parse --show-toplevel)"
inventory=docs/test-inventory.csv
events=$(mktemp "${TMPDIR:-/tmp}/tnnl-test-events.XXXXXXXX")
trap 'rm -f "$events"' EXIT
if ! go test -race -count=1 -json ./... >"$events"; then
  cat "$events" >&2
  exit 1
fi

outdir=${TMPDIR:-/tmp}
if [[ "$mode" == --write ]]; then
  outdir=docs
fi
work=$(mktemp -d "$outdir/.test-inventory.XXXXXXXX")
trap 'rm -rf "$events" "$work"' EXIT
go run script/test-inventory.go <"$events" >"$work/test-inventory.csv"

if [[ "$mode" == --write ]]; then
  mv "$work/test-inventory.csv" "$inventory"
elif ! diff -u -L "$inventory" -L "generated $inventory" "$inventory" "$work/test-inventory.csv"; then
  echo "Regenerate the inventory with bash script/test-inventory.sh --write" >&2
  exit 1
fi
