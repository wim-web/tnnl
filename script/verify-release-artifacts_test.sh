#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
verifier="$repo_root/script/verify-release-artifacts.sh"
bash_path="$(command -v bash)"
host_tar="$(command -v tar || true)"

if [[ -z "$host_tar" ]]; then
  echo "tar is required to run release artifact verifier tests" >&2
  exit 1
fi

umask 077
fixture_root="$(mktemp -d "${TMPDIR:-/tmp}/tnnl-release-verifier-test.XXXXXX")"
trap 'rm -rf "$fixture_root"' EXIT

dist="$fixture_root/dist"
source_dir="$fixture_root/source"
tool_dir="$fixture_root/tools"
host_os="$(GOTOOLCHAIN=local go env GOHOSTOS)"
host_arch="$(GOTOOLCHAIN=local go env GOHOSTARCH)"
asset="tnnl_${host_os}_${host_arch}.tar.gz"
other_os=darwin
if [[ "$host_os" == darwin ]]; then
  other_os=linux
fi
other_asset="tnnl_${other_os}_amd64.tar.gz"
tar_called="$fixture_root/tar-called"
mkdir -p "$dist" "$source_dir" "$tool_dir"

# Run the same shell step and platform list that gate publication.
mkdir "$fixture_root/script"
ln -s "$verifier" "$fixture_root/script/verify-release-artifacts.sh"
ruby -ryaml -e '
  job = YAML.load_file(ARGV[0]).fetch("jobs").fetch("verify")
  File.write(ARGV[1], job.fetch("steps").find { |step| step["run"] }.fetch("run"))
  puts job.fetch("strategy").fetch("matrix").fetch("include").map { |row| row.fetch("platform") }
' "$repo_root/.github/workflows/release-artifacts.yml" "$fixture_root/verify-job" > "$fixture_root/platforms"

run_verify_job() {
  (cd "$fixture_root" && PLATFORM="$1" RELEASE_TAG="$2" "$bash_path" -eo pipefail verify-job)
}

export VERIFY_RELEASE_TEST_HOST_TAR="$host_tar"
export VERIFY_RELEASE_TEST_TAR_CALLED="$tar_called"
cat >"$tool_dir/tar" <<'EOF'
#!/bin/sh
: >"$VERIFY_RELEASE_TEST_TAR_CALLED"
exec "$VERIFY_RELEASE_TEST_HOST_TAR" "$@"
EOF
chmod 0755 "$tool_dir/tar"
export PATH="$tool_dir:$PATH"

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

cat >"$source_dir/main.go" <<'EOF'
package main

import "os"

var version = "dev"

func main() {
	if len(os.Args) != 2 || os.Args[1] != "version" {
		os.Exit(64)
	}
	os.Stdout.WriteString(version + "\n")
}
EOF

package_binary() {
  local version="$1" os="${2:-$host_os}" arch="${3:-$host_arch}"
  GO111MODULE=off GOTOOLCHAIN=local CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
    go build -ldflags="-s -w -X main.version=$version" -o "$source_dir/tnnl" "$source_dir/main.go"
  "$host_tar" -czf "$dist/tnnl_${os}_${arch}.tar.gz" -C "$source_dir" tnnl
}

write_checksums() {
  if command -v sha256sum >/dev/null 2>&1; then
    (cd "$dist" && sha256sum *.tar.gz >checksums.txt)
  elif command -v shasum >/dev/null 2>&1; then
    (cd "$dist" && shasum -a 256 *.tar.gz >checksums.txt)
  else
    fail "sha256sum or shasum is required to build the test fixture"
  fi
}

package_release() {
  local version="$1" os arch
  for os in darwin linux; do
    for arch in amd64 arm64; do
      package_binary "$version" "$os" "$arch"
    done
  done
  write_checksums
}

expect_success() {
  local description="$1"
  shift
  local output

  if ! output="$("$bash_path" "$verifier" "$@" 2>&1)"; then
    fail "$description: verifier failed: $output"
  fi
}

expect_failure() {
  local description="$1"
  local expected="$2"
  shift 2
  local output status

  set +e
  output="$("$bash_path" "$verifier" "$@" 2>&1)"
  status=$?
  set -e

  if ((status == 0)); then
    fail "$description: verifier unexpectedly succeeded"
  fi
  if [[ "$output" != *"$expected"* ]]; then
    fail "$description: output $output does not contain $expected"
  fi
}

package_release "1.2.3"
cp "$dist/checksums.txt" "$fixture_root/valid-checksums"
cp "$dist/$asset" "$fixture_root/native-release.tar.gz"

expect_success "valid release" "v1.2.3" "$dist" "$asset"

unlisted_asset="tnnl_unlisted.tar.gz"
cp "$dist/$asset" "$dist/$unlisted_asset"
expect_failure "unlisted publishable asset" "unexpected release archive" "v1.2.3" "$dist" "$asset"
rm -f "$dist/$unlisted_asset"

awk '{ rows[NR] = toupper($1) " *" $2 } END { for (i = NR; i > 0; i--) print rows[i] }' \
  "$fixture_root/valid-checksums" >"$dist/checksums.txt"
expect_success "unordered GNU binary checksum entries" "v1.2.3" "$dist" "$asset"

awk -v asset="$asset" '$2 != asset' "$fixture_root/valid-checksums" >"$dist/checksums.txt"
rm -f "$tar_called"
expect_failure "asset missing from manifest" "exactly one correct SHA-256" "v1.2.3" "$dist" "$asset"
if [[ -e "$tar_called" ]]; then
  fail "asset missing from manifest: archive extraction ran without an asset checksum"
fi

awk -v asset="$other_asset" '$2 != asset' "$fixture_root/valid-checksums" >"$dist/checksums.txt"
printf '%064d  %s\n' 0 "$other_asset" >>"$dist/checksums.txt"
rm -f "$tar_called"
expect_failure "corrupt non-native checksum" "$other_asset" "v1.2.3" "$dist" "$asset"
if [[ -e "$tar_called" ]]; then
  fail "corrupt checksum: archive extraction ran before the complete manifest passed"
fi

cp "$fixture_root/valid-checksums" "$dist/checksums.txt"
awk -v asset="$other_asset" '$2 == asset' "$fixture_root/valid-checksums" >>"$dist/checksums.txt"
expect_failure "duplicate checksum" "exactly one correct SHA-256" "v1.2.3" "$dist" "$asset"

mv "$dist/$other_asset" "$fixture_root/$other_asset"
write_checksums
expect_failure "missing platform and checksum" "release asset not found: $dist/$other_asset" "v1.2.3" "$dist" "$asset"

cp "$dist/tnnl_${other_os}_arm64.tar.gz" "$dist/$other_asset"
write_checksums
expect_failure "wrong non-native CPU" "$other_asset: incompatible executable" "v1.2.3" "$dist" "$asset"

cp "$dist/tnnl_${host_os}_amd64.tar.gz" "$dist/$other_asset"
write_checksums
expect_failure "wrong non-native format" "$other_asset: incompatible executable" "v1.2.3" "$dist" "$asset"

"$host_tar" -czf "$dist/$other_asset" -C "$source_dir" main.go
write_checksums
expect_failure "missing non-native executable" "$other_asset must contain one executable tnnl" "v1.2.3" "$dist" "$asset"
mv "$fixture_root/$other_asset" "$dist/$other_asset"

package_binary "dev"
write_checksums
expect_failure "development version" "release version mismatch: got dev, want 1.2.3" "v1.2.3" "$dist" "$asset"
if output=$(run_verify_job "${host_os}_${host_arch}" v1.2.3 2>&1) || [[ "$output" != *"got dev, want 1.2.3"* ]]; then
  fail "tagged workflow accepted the native dev binary or failed for the wrong reason: $output"
fi
cp "$dist/$asset" "$fixture_root/native-dev.tar.gz"

expect_failure "unsupported asset" "unsupported release asset" "v1.2.3" "$dist" "missing.tar.gz"
expect_failure "invalid tag" "invalid release tag" "1.2.3" "$dist" "$asset"

empty_path="$fixture_root/empty-path"
mkdir -p "$empty_path"
set +e
no_checksum_output="$(PATH="$empty_path" "$bash_path" "$verifier" "v1.2.3" "$dist" "$asset" 2>&1)"
no_checksum_status=$?
set -e
if ((no_checksum_status == 0)); then
  fail "missing checksum tool: verifier unexpectedly succeeded"
fi
if [[ "$no_checksum_output" != *"sha256sum or shasum is required"* ]]; then
  fail "missing checksum tool: output $no_checksum_output does not explain the requirement"
fi

package_release "1.2.3-SNAPSHOT-deadbee"
expect_success "snapshot release" "--allow-snapshot" "v1.2.3-SNAPSHOT-deadbee" "$dist" "$asset"
expect_failure "snapshot requires opt-in" "invalid release tag" "v1.2.3-SNAPSHOT-deadbee" "$dist" "$asset"
echo '{"version":"1.2.3-SNAPSHOT-deadbee"}' > "$dist/metadata.json"
run_verify_job "${host_os}_${host_arch}" ""

# Replay all four jobs on one host. Save each real target's file(1) header,
# then use locally executable Go archives for the version commands.
while IFS= read -r platform; do
  archive="tnnl_$platform.tar.gz"
  "$host_tar" -xOzf "$dist/$archive" tnnl > "$source_dir/header-sample"
  file -b "$source_dir/header-sample" > "$fixture_root/$archive.header"
  if [[ "$platform" == linux_arm64 ]]; then
    cp "$fixture_root/native-dev.tar.gz" "$dist/$archive"
  else
    cp "$fixture_root/native-release.tar.gz" "$dist/$archive"
  fi
done < "$fixture_root/platforms"
write_checksums
export VERIFY_RELEASE_TEST_HEADERS="$fixture_root"
cat > "$tool_dir/file" <<'EOF'
#!/bin/sh
archive=$(basename "$(dirname "$2")")
cat "$VERIFY_RELEASE_TEST_HEADERS/$archive.header"
EOF
chmod 0755 "$tool_dir/file"
rejected=()
while IFS= read -r platform; do
  if ! output=$(run_verify_job "$platform" v1.2.3 2>&1); then
    [[ "$output" == *"release version mismatch: got dev, want 1.2.3"* ]] || fail "$platform: $output"
    rejected+=("$platform")
  fi
done < "$fixture_root/platforms"
[[ "${rejected[*]:-}" == linux_arm64 ]] || fail "expected only the Linux arm64 dev binary to fail: ${rejected[*]:-}"
echo "release matrix rejected linux_arm64 at dev and accepted the other three at 1.2.3"
echo "release artifact verifier fixture tests passed"
