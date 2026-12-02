package update

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/mod/module"
	"golang.org/x/mod/zip"
)

func TestUpdateInstalledTargetFiles(t *testing.T) {
	candidate := useTargetRelease(t)
	cli := filepath.Join(t.TempDir(), "fixture")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", cli, "./testdata/tnnl")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, output)
	}

	for _, tt := range []struct {
		name, filename              string
		inTemp, linked, executeOnly bool
	}{
		{name: "second installed copy", filename: "tnnl"},
		{name: "renamed", filename: "my-tnnl"},
		{name: "symlink to renamed", filename: "my-tnnl", linked: true},
		{name: "ordinary temp directory", filename: "tnnl", inTemp: true},
		{name: "execute-only", filename: "tnnl", executeOnly: true},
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
			if tt.executeOnly {
				if err := os.Chmod(self, 0o111); err != nil {
					t.Fatal(err)
				}
			}

			command := exec.CommandContext(t.Context(), launch, "update")
			command.Env = append(os.Environ(), "TMPDIR="+tmp, "PATH="+filepath.Dir(other)+string(os.PathListSeparator)+dir)
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("update: %v\n%s", err, output)
			}
			if tt.executeOnly {
				info, err := os.Stat(self)
				if err != nil {
					t.Fatal(err)
				}
				if info.Mode().Perm() != 0o111 {
					t.Errorf("installed mode = %o, want 111", info.Mode().Perm())
				}
				if err := os.Chmod(self, 0o700); err != nil {
					t.Fatal(err)
				}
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
		name, target           string
		onPath, update, legacy bool
	}{
		{name: "installed on PATH", target: "tnnl-v1", onPath: true, update: true},
		{name: "go install v0.4.0 without version command", target: "tnnl", onPath: true, update: true, legacy: true},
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
			if tt.legacy {
				installLegacyFixture(t, base)
			} else {
				writeTargetFixture(t, target, versionScript("1.0.0"))
			}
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
			if tt.legacy && string(output) != "updated: v0.4.0 -> v1.2.3\n" {
				t.Errorf("go run update output = %q, want an update from v0.4.0", output)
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

// Install a versioned main module from a file-only Go proxy. Like v0.4.0,
// the fixture exits unsuccessfully when invoked with the version subcommand.
func installLegacyFixture(t *testing.T, binDir string) {
	t.Helper()
	mod := module.Version{Path: "github.com/wim-web/tnnl", Version: "v0.4.0"}
	src, proxy := t.TempDir(), t.TempDir()
	goMod := []byte("module " + mod.Path + "\n\ngo 1.22\n")
	writeTargetFixture(t, filepath.Join(src, "go.mod"), goMod)
	writeTargetFixture(t, filepath.Join(src, "main.go"), []byte("package main\nimport \"os\"\nfunc main() { os.Exit(1) }\n"))
	base := filepath.Join(proxy, mod.Path, "@v", mod.Version)
	writeTargetFixture(t, filepath.Join(filepath.Dir(base), "list"), []byte(mod.Version+"\n"))
	writeTargetFixture(t, base+".mod", goMod)
	writeTargetFixture(t, base+".info", []byte(`{"Version":"v0.4.0","Time":"2024-01-01T00:00:00Z"}`))
	archive, err := os.Create(base + ".zip")
	if err != nil {
		t.Fatal(err)
	}
	zipErr := zip.CreateFromDir(archive, mod, src)
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if zipErr != nil {
		t.Fatal(zipErr)
	}
	command := exec.CommandContext(t.Context(), "go", "install", "-mod=mod", "-modcacherw", mod.String())
	proxyURL := url.URL{Scheme: "file", Path: proxy}
	command.Env = append(os.Environ(), "GOPROXY="+proxyURL.String(), "GOSUMDB=off", "GONOPROXY=none",
		"GOMODCACHE="+t.TempDir(), "GOBIN="+binDir, "GOTOOLCHAIN=local")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("install legacy fixture: %v\n%s", err, output)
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
