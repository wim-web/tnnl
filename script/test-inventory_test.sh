#!/usr/bin/env bash
set -euo pipefail

root=$(git rev-parse --show-toplevel)
work=$(mktemp -d "${TMPDIR:-/tmp}/tnnl-inventory-test.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/repo"/{docs,script,other}
cd "$work/repo"
git init -q
cp "$root"/script/test-inventory.{go,sh} script/
cat >go.mod <<'EOF'
module example.org/inventory

go 1.26
EOF
cat >names_test.go <<'EOF'
package inventory

import (
	"os"
	"strings"
	"testing"
)

func TestNames(t *testing.T) {
	data, err := os.ReadFile("cases.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range strings.Fields(string(data)) {
		t.Run(name, func(t *testing.T) {})
	}
}
EOF
cat >other/names_test.go <<'EOF'
package other_test

import "testing"

func TestNames(t *testing.T) {
	t.Run("same", func(t *testing.T) { t.Skip("fixture") })
}
EOF
cat >other/inactive_test.go <<'EOF'
//go:build ignore

package other_test

import "testing"

func TestNames(t *testing.T) {}
EOF
printf '%s\n' same old >cases.txt
printf '%s\n' '{"previous_run":"FAIL","mutation":"detected"}' >docs/test-audit-evidence.json
cp docs/test-audit-evidence.json "$work/evidence.json"

inventory=docs/test-inventory.csv
bash script/test-inventory.sh --write
cp "$inventory" "$work/baseline.csv"
grep -Fx 'go-case,.,,TestNames/same' "$inventory"
grep -Fx 'go-case,other,,TestNames/same' "$inventory"
grep -Fx 'go-declaration,names_test.go,9,TestNames' "$inventory"
grep -Fx 'go-declaration,other/names_test.go,5,TestNames' "$inventory"
if grep -q '^go-declaration,other/inactive_test.go,' "$inventory"; then
  echo "inventory attributed a case to an inactive Go file" >&2
  exit 1
fi
bash script/test-inventory.sh --write
cmp "$work/baseline.csv" "$inventory"
(cd other && bash ../script/test-inventory.sh --check)

expect_diff() {
  if bash script/test-inventory.sh --check >"$work/diff" 2>&1; then
    echo "expected inventory check to report $1" >&2
    exit 1
  fi
  grep -Fx -- "$1" "$work/diff" || { cat "$work/diff" >&2; return 1; }
  cmp "$work/baseline.csv" "$inventory"
}

# Change only the input to the table test. Its source hash stays constant.
printf '%s\n' same old new >cases.txt
expect_diff '+go-case,.,,TestNames/new'
printf '%s\n' same >cases.txt
expect_diff '-go-case,.,,TestNames/old'

printf '\n' >other/moved_test.go
cat other/names_test.go >>other/moved_test.go
rm other/names_test.go
expect_diff '+go-declaration,other/moved_test.go,6,TestNames'
grep -Eq '^\+sha256,other/moved_test\.go,,[0-9a-f]{64}$' "$work/diff"
grep -Eq '^-sha256,other/names_test\.go,,[0-9a-f]{64}$' "$work/diff"

bash script/test-inventory.sh --write
bash script/test-inventory.sh --check
cp "$inventory" "$work/last-success.csv"
rm cases.txt
if bash script/test-inventory.sh --write >"$work/failed-run" 2>&1; then
  echo "inventory accepted a failed Go test" >&2
  exit 1
fi
grep -Fq 'cases.txt' "$work/failed-run"
cmp "$work/last-success.csv" "$inventory"
cmp "$work/evidence.json" docs/test-audit-evidence.json
