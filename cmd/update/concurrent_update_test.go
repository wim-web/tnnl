package update

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestConcurrentUpdatesKeepNewerInstallation(t *testing.T) {
	const targetEnv = "TNNL_TEST_CONCURRENT_UPDATE_TARGET"
	if path := os.Getenv(targetEnv); path != "" {
		if err := localRelease(t, path, "2.0.0", nil).run(t.Context(), io.Discard); err != nil {
			t.Fatal(err)
		}
		return
	}

	path := filepath.Join(t.TempDir(), binaryName)
	writeInstalledVersion(t, path, "1.0.0")
	older := localRelease(t, path, "1.2.3", func() {
		// Finish the other process's update while this one is downloading.
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestConcurrentUpdatesKeepNewerInstallation$")
		cmd.Env = []string{targetEnv + "=" + path}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("newer updater: %v\n%s", err, out)
		}
		assertInstalledVersion(t, path, "2.0.0")
	})

	err := older.run(t.Context(), io.Discard)
	assertInstalledVersion(t, path, "2.0.0")
	if err == nil {
		t.Fatal("older updater reported success after the target changed")
	}
}

func TestUpdateCommitLocksOnlyItsTarget(t *testing.T) {
	const targetEnv = "TNNL_TEST_CHECK_UPDATE_LOCK"
	if path := os.Getenv(targetEnv); path != "" {
		tryLock := func(path string) error {
			ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
			defer cancel()
			lock, err := lockUpdateTarget(ctx, path)
			if err == nil {
				lock.Close()
			}
			return err
		}
		if err := tryLock(filepath.Join(filepath.Dir(path), "other")); err != nil {
			t.Fatalf("unrelated installation is busy: %v", err)
		}
		if err := tryLock(path); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("competing lock during version recheck returned %v, want deadline exceeded", err)
		}
		return
	}

	dir := t.TempDir()
	path := filepath.Join(dir, binaryName)
	writeInstalledVersion(t, filepath.Join(dir, "other"), "1.0.0")
	result := filepath.Join(dir, "probe-result")
	t.Setenv("TNNL_TEST_LOCK_HELPER", os.Args[0])
	t.Setenv("TNNL_TEST_LOCK_RESULT", result)
	const script = `#!/bin/sh
if [ -n "$TNNL_TEST_CHECK_UPDATE_LOCK" ]; then
    "$TNNL_TEST_LOCK_HELPER" -test.run='^TestUpdateCommitLocksOnlyItsTarget$' > "$TNNL_TEST_LOCK_RESULT" || exit 1
fi
echo 1.0.0
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	release := localRelease(t, path, "2.0.0", func() { t.Setenv(targetEnv, path) })
	err := release.run(t.Context(), io.Discard)
	output, readErr := os.ReadFile(result)
	if err != nil || readErr != nil {
		t.Fatalf("update: %v, version recheck: %v\n%s", err, readErr, output)
	}
	assertInstalledVersion(t, path, "2.0.0")
}

func TestUpdateChecksIdentityAndVersionAtCommit(t *testing.T) {
	for _, tt := range []struct {
		name       string
		newInode   bool
		newVersion string
	}{
		{"another file with the same version", true, "1.0.0"},
		{"another version in the same file", false, "1.1.0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), binaryName)
			writeInstalledVersion(t, path, "1.0.0")
			release := localRelease(t, path, "1.2.3", func() {
				if tt.newInode {
					replacement := filepath.Join(filepath.Dir(path), "other")
					writeInstalledVersion(t, replacement, tt.newVersion)
					if err := os.Rename(replacement, path); err != nil {
						t.Fatal(err)
					}
				} else {
					writeInstalledVersion(t, path, tt.newVersion)
				}
			})
			err := release.run(t.Context(), io.Discard)
			assertInstalledVersion(t, path, tt.newVersion)
			if err == nil {
				t.Error("update reported success after the target changed")
			}
		})
	}
}

func TestUpdateRequiresReadableVersionAtCommit(t *testing.T) {
	path := filepath.Join(t.TempDir(), binaryName)
	writeInstalledVersion(t, path, "dev")
	const unavailable = "#!/bin/sh\nexit 1\n"
	release := localRelease(t, path, "1.2.3", func() {
		if err := os.WriteFile(path, []byte(unavailable), 0o755); err != nil {
			t.Fatal(err)
		}
	})
	if err := release.run(t.Context(), io.Discard); err == nil {
		t.Fatal("update reported success without verifying the installed version")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != unavailable {
		t.Fatalf("installed file = %q, want original contents (error %v)", got, err)
	}
}

func TestUpdateRejectsTargetSymlinkCreatedDuringRecheck(t *testing.T) {
	path := filepath.Join(t.TempDir(), binaryName)
	const script = `#!/bin/sh
if [ "$TNNL_TEST_LINK_TARGET" = yes ]; then
    mv "$0" "$0.saved" && ln -s "$0.saved" "$0" || exit 1
fi
echo 1.0.0
`
	writeTargetFixture(t, path, []byte(script))
	release := localRelease(t, path, "1.2.3", func() { t.Setenv("TNNL_TEST_LINK_TARGET", "yes") })
	if err := release.run(t.Context(), io.Discard); err == nil {
		t.Error("update replaced a target that became a symlink during the version recheck")
	}
	if got, err := os.Readlink(path); err != nil || got != path+".saved" {
		t.Errorf("installed link = %q, %v, want %q", got, err, path+".saved")
	}
}

func TestUpdatePreservesChmodDuringVersionRecheck(t *testing.T) {
	path := filepath.Join(t.TempDir(), binaryName)
	const script = `#!/bin/sh
if [ "$TNNL_TEST_RESTRICT_MODE" = yes ]; then
    chmod 700 "$0" || exit 1
fi
echo 1.0.0
`
	writeTargetFixture(t, path, []byte(script))
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	release := localRelease(t, path, "1.2.3", func() { t.Setenv("TNNL_TEST_RESTRICT_MODE", "yes") })
	if err := release.run(t.Context(), io.Discard); err != nil {
		t.Fatal(err)
	}
	assertInstalledVersion(t, path, "1.2.3")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o700 {
		t.Errorf("installed mode = %o after chmod 700 during recheck", got)
	}
}

func TestUpdateLockSurvivesTargetRename(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, binaryName)
	writeInstalledVersion(t, path, "1.0.0")
	lock, err := lockUpdateTarget(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()

	newPath := filepath.Join(dir, "new")
	writeInstalledVersion(t, newPath, "2.0.0")
	if err := os.Rename(newPath, path); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	competing, err := lockUpdateTarget(ctx, path)
	if err == nil {
		competing.Close()
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("competing lock after target rename = %v, want deadline exceeded", err)
	}
}

func TestUpdateRejectsSidecarSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, binaryName)
	writeInstalledVersion(t, path, "1.0.0")
	if err := os.Symlink("missing", filepath.Join(dir, ".tnnl.update.lock")); err != nil {
		t.Fatal(err)
	}
	if err := localRelease(t, path, "1.2.3", nil).run(t.Context(), io.Discard); err == nil {
		t.Error("update succeeded with symlink at lock path")
	}
	assertInstalledVersion(t, path, "1.0.0")
	if _, err := os.Lstat(filepath.Join(dir, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("lock symlink destination stat = %v, want absent", err)
	}
}

func TestUpdateVersionPrecedence(t *testing.T) {
	for _, tt := range []struct {
		name     string
		current  string
		release  string
		installs bool
		wantErr  bool
	}{
		{"older latest", "2.0.0", "1.2.3", false, true},
		{"numeric minor", "1.9.0", "1.10.0", true, false},
		{"development build", "dev", "1.2.3", true, false},
		{"pseudo version ahead of release", "1.2.4-0.20260717190216-abcdef123456", "1.2.3", false, true},
		{"release following pseudo version", "1.2.4-0.20260717190216-abcdef123456", "1.2.4", true, false},
		{"older prerelease", "1.2.3-rc.10", "1.2.3-rc.2", false, true},
		{"same precedence", "1.2.3+local", "1.2.3", false, false},
		{"unknown installed version", "custom", "1.2.3", false, true},
		{"unknown release", "dev", "nightly", false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), binaryName)
			writeInstalledVersion(t, path, tt.current)
			downloaded := false
			release := localRelease(t, path, tt.release, func() { downloaded = true })
			err := release.run(t.Context(), io.Discard)
			if (err != nil) != tt.wantErr {
				t.Errorf("update error = %v, want error %v", err, tt.wantErr)
			}
			if downloaded != tt.installs {
				t.Errorf("requested archive = %v, want %v", downloaded, tt.installs)
			}
			want := tt.current
			if tt.installs {
				want = tt.release
			}
			assertInstalledVersion(t, path, want)
		})
	}
}

func writeInstalledVersion(t *testing.T, path, version string) {
	t.Helper()
	if err := os.WriteFile(path, versionScript(version), 0o755); err != nil {
		t.Fatal(err)
	}
}

func assertInstalledVersion(t *testing.T, path, want string) {
	t.Helper()
	got, err := readBinaryVersion(t.Context(), path)
	if err != nil || got != want {
		t.Fatalf("installed version = %q, want %q (error %v)", got, want, err)
	}
}

// localRelease serves a real archive and checksum through an in-memory transport.
func localRelease(t *testing.T, path, version string, onArchive func()) updater {
	t.Helper()
	const base = "https://release.test/releases"
	tag := "v" + version
	archive := archiveWithBinary(t, versionScript(version))
	manifest := checksumManifest(testAssetName, archive)
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		res := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: http.NoBody}
		switch req.URL.Path {
		case "/releases/latest":
			res.StatusCode = http.StatusFound
			res.Header.Set("Location", base+"/tag/"+tag)
		case "/releases/download/" + tag + "/" + testAssetName:
			if onArchive != nil {
				onArchive()
			}
			res.Body = io.NopCloser(bytes.NewReader(archive))
		case "/releases/download/" + tag + "/checksums.txt":
			res.Body = io.NopCloser(bytes.NewReader(manifest))
		default:
			return nil, fmt.Errorf("unexpected request %s", req.URL.Path)
		}
		return res, nil
	})}
	return updater{
		client:         client,
		limits:         defaultUpdateLimits(),
		latestURL:      base + "/latest",
		goos:           "testos",
		goarch:         "testarch",
		executablePath: func() (string, error) { return path, nil },
	}
}
