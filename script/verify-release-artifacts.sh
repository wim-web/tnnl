#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C

usage="usage: verify-release-artifacts.sh [--allow-snapshot] vX.Y.Z DIST_DIR ASSET_NAME"
allow_snapshot=0
if [[ "${1:-}" == "--allow-snapshot" ]]; then
  allow_snapshot=1
  shift
fi
if (($# != 3)); then
  echo "$usage" >&2
  exit 2
fi

tag="$1"
dist="$2"
asset="$3"

valid_tag=0
if [[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  valid_tag=1
elif ((allow_snapshot == 1)) &&
  [[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+-SNAPSHOT-[0-9A-Za-z][0-9A-Za-z.-]*$ ]]; then
  valid_tag=1
fi
if ((valid_tag == 0)); then
  echo "invalid release tag: $tag (want vX.Y.Z; snapshots require --allow-snapshot)" >&2
  exit 1
fi
if [[ ! -d "$dist" ]]; then
  echo "release dist directory not found: $dist" >&2
  exit 1
fi
if [[ ! -f "$dist/checksums.txt" ]]; then
  echo "release checksum manifest not found: $dist/checksums.txt" >&2
  exit 1
fi
archives=(tnnl_{darwin,linux}_{amd64,arm64}.tar.gz)
selected=0
for archive in "${archives[@]}"; do
  if [[ ! -f "$dist/$archive" ]]; then
    echo "release asset not found: $dist/$archive" >&2
    exit 1
  fi
  if [[ "$archive" == "$asset" ]]; then
    selected=1
  fi
done
if ((selected == 0)); then
  echo "unsupported release asset: $asset" >&2
  exit 1
fi
found=("$dist"/*.tar.gz)
if ((${#found[@]} != ${#archives[@]})); then
  echo "unexpected release archive in $dist (want only ${archives[*]})" >&2
  exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
  checksum=(sha256sum)
elif command -v shasum >/dev/null 2>&1; then
  checksum=(shasum -a 256)
else
  echo "sha256sum or shasum is required to verify release artifacts" >&2
  exit 1
fi

# Check the whole manifest. A checksum tool in check mode accepts duplicate rows.
computed="$(cd "$dist" && "${checksum[@]}" "${archives[@]}")"
listed="$(awk '
  NF == 0 { next }
  NF != 2 { print "invalid checksum manifest entry at line " NR > "/dev/stderr"; exit 1 }
  { sub(/^\*/, "", $2); print tolower($1) "  " $2 }
' "$dist/checksums.txt" | sort -k2,2)"
if ! diff -u <(printf '%s\n' "$computed") <(printf '%s\n' "$listed") >&2; then
  echo "checksums.txt must contain exactly one correct SHA-256 per release archive" >&2
  exit 1
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

for archive in "${archives[@]}"; do
  dir="$tmp/$archive"
  mkdir "$dir"
  member="$(tar -tzf "$dist/$archive" | awk '$0 == "tnnl" || $0 == "./tnnl"')"
  if [[ "$member" != tnnl && "$member" != ./tnnl ]] ||
    ! tar -xzf "$dist/$archive" -C "$dir" "$member" ||
    [[ ! -f "$dir/tnnl" || -L "$dir/tnnl" || ! -x "$dir/tnnl" ]]; then
    echo "$archive must contain one executable tnnl" >&2
    exit 1
  fi

  case "$archive" in
    tnnl_darwin_amd64.tar.gz) header='Mach-O 64-bit (x86_64 executable|executable x86_64)' ;;
    tnnl_darwin_arm64.tar.gz) header='Mach-O 64-bit (arm64 executable|executable arm64)' ;;
    tnnl_linux_amd64.tar.gz)  header='ELF 64-bit LSB (pie )?executable, x86-64' ;;
    tnnl_linux_arm64.tar.gz)  header='ELF 64-bit LSB (pie )?executable, (ARM )?aarch64' ;;
  esac
  kind="$(file -b "$dir/tnnl")"
  if [[ ! "$kind" =~ ^$header(,|$) ]]; then
    echo "$archive: incompatible executable format or architecture: $kind" >&2
    exit 1
  fi
done

expected="${tag#v}"
actual="$("$tmp/$asset/tnnl" version)"
if [[ "$actual" != "$expected" ]]; then
  echo "release version mismatch: got $actual, want $expected" >&2
  exit 1
fi
printf '%s version: %s\n' "$asset" "$actual"
