package update

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestUpdateInstalledTargetFiles(t *testing.T) {
	candidate := useTargetRelease(t)
	cli := filepath.Join(t.TempDir(), "fixture")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", cli, "./testdata/tnnl")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, output)
	}

	for _, tt := range []struct {
		name, filename string
		inTemp, linked bool
	}{
		{name: "second installed copy", filename: "tnnl"},
		{name: "renamed", filename: "my-tnnl"},
		{name: "symlink to renamed", filename: "my-tnnl", linked: true},
		{name: "ordinary temp directory", filename: "tnnl", inTemp: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tmp, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if tt.inTemp {
				dir = tmp
			}
			self := filepath.Join(dir, tt.filename)
			copyResolverExecutable(t, cli, self)
			launch := self
			if tt.linked {
				launch = filepath.Join(t.TempDir(), "tnnl")
				if err := os.Symlink(self, launch); err != nil {
					t.Fatal(err)
				}
			}
			other := filepath.Join(t.TempDir(), "tnnl")
			writeTargetFixture(t, other, versionScript("1.0.0"))
			selfBefore := readTargetFixture(t, self)
			otherBefore := readTargetFixture(t, other)

			command := exec.CommandContext(t.Context(), launch, "update")
			command.Env = append(os.Environ(), "TMPDIR="+tmp, "PATH="+filepath.Dir(other)+string(os.PathListSeparator)+dir)
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("update: %v\n%s", err, output)
			}
			if got := readTargetFixture(t, self); bytes.Equal(got, selfBefore) || !bytes.Equal(got, candidate) {
				t.Errorf("launched executable %q was not replaced with the release", self)
			}
			if !bytes.Equal(readTargetFixture(t, other), otherBefore) {
				t.Errorf("other installation %q changed", other)
			}
			if tt.linked {
				if dest, err := os.Readlink(launch); err != nil || dest != self {
					t.Errorf("launch symlink after update = %q, %v; want %q", dest, err, self)
				}
			}
		})
	}
}

func TestUpdateGoRunTargetFiles(t *testing.T) {
	candidate := useTargetRelease(t)
	// Observe the executable before go run removes its work directory. The Go
	// tool keeps its usual PATH; only the update command sees the fixture PATH.
	const observer = `#!/bin/sh
set -eu
dir=$(cd -P "$(dirname "$1")" && pwd -P)
printf '%s/%s' "$dir" "${1##*/}" > "$TNNL_TEST_CASE/self.path"
cp "$1" "$TNNL_TEST_CASE/self.before"
status=0
PATH="$TNNL_TEST_PATH" "$@" || status=$?
cp "$1" "$TNNL_TEST_CASE/self.after"
exit "$status"
`
	toolsDir := t.TempDir()
	writeTargetFixture(t, filepath.Join(toolsDir, "observe-update"), []byte(observer))
	t.Setenv("PATH", toolsDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	for _, tt := range []struct {
		name, target   string
		onPath, update bool
	}{
		{name: "installed on PATH", target: "tnnl-v1", onPath: true, update: true},
		{name: "no installation on PATH", target: "tnnl-v1"},
		{name: "PATH link to Go build output", target: "go-build123/b001/exe/tnnl", onPath: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			base, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			pathDir := t.TempDir()
			entry := filepath.Join(pathDir, "tnnl")
			target := filepath.Join(base, tt.target)
			writeTargetFixture(t, target, versionScript("1.0.0"))
			if tt.onPath {
				if err := os.Symlink(target, entry); err != nil {
					t.Fatal(err)
				}
			}
			want := readTargetFixture(t, target)
			if tt.update {
				want = candidate
			} else {
				t.Setenv("TNNL_TEST_RELEASE_DIR", "") // any release request fails
			}
			t.Setenv("TNNL_TEST_CASE", base)
			t.Setenv("TNNL_TEST_PATH", pathDir)
			// Giving the Go executable the release version protects a shared build
			// cache even if a regression selects that executable for replacement.
			command := exec.CommandContext(t.Context(), "go", "run", "-exec=observe-update",
				"-ldflags=-X github.com/wim-web/tnnl/internal/buildinfo.linkerVersion=1.2.3", "./testdata/tnnl", "update")
			output, err := command.CombinedOutput()
			if tt.update && err != nil {
				t.Fatalf("go run update: %v\n%s", err, output)
			}
			if !tt.update {
				self := string(readTargetFixture(t, filepath.Join(base, "self.path")))
				if err == nil || !strings.Contains(string(output), self) || !strings.Contains(string(output), "PATH") {
					t.Errorf("expected a diagnostic naming %q and PATH, got %v\n%s", self, err, output)
				}
				if tt.onPath && !strings.Contains(string(output), target) {
					t.Errorf("diagnostic omits rejected target %q: %s", target, output)
				}
			}
			if !bytes.Equal(readTargetFixture(t, filepath.Join(base, "self.before")), readTargetFixture(t, filepath.Join(base, "self.after"))) {
				t.Error("go run executable changed")
			}
			if !bytes.Equal(readTargetFixture(t, target), want) {
				t.Errorf("unexpected contents of %q after go run update", target)
			}
			if tt.onPath {
				if dest, err := os.Readlink(entry); err != nil || dest != target {
					t.Errorf("PATH symlink after update = %q, %v; want %q", dest, err, target)
				}
			}
		})
	}
}

func useTargetRelease(t *testing.T) []byte {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("requires a supported release platform")
	}
	t.Setenv("GOPROXY", "off")
	dir := t.TempDir()
	t.Setenv("TNNL_TEST_RELEASE_DIR", dir)
	candidate := versionScript("1.2.3")
	archive := archiveWithBinary(t, candidate)
	asset := fmt.Sprintf("tnnl_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	writeTargetFixture(t, filepath.Join(dir, asset), archive)
	writeTargetFixture(t, filepath.Join(dir, "checksums.txt"), checksumManifest(asset, archive))
	return candidate
}

func writeTargetFixture(t *testing.T, name string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, data, 0o755); err != nil {
		t.Fatal(err)
	}
}

func readTargetFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
