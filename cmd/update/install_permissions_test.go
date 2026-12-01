package update

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceExecutablePreservesOrdinaryPermissions(t *testing.T) {
	candidatePath := filepath.Join(t.TempDir(), "candidate")
	if err := os.WriteFile(candidatePath, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		installed os.FileMode
		want      os.FileMode
	}{
		{0o700, 0o700},
		{0o750, 0o750},
		{0o755, 0o755},
		{0o777, 0o777},
		{0o750 | os.ModeSetuid, 0o750},
		{0o750 | os.ModeSetgid, 0o750},
		{0o750 | os.ModeSticky, 0o750},
	} {
		t.Run(tt.installed.String(), func(t *testing.T) {
			currentPath := filepath.Join(t.TempDir(), "tnnl")
			if err := os.WriteFile(currentPath, []byte("old"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(currentPath, tt.installed); err != nil {
				t.Fatal(err)
			}
			before := snapshotReplacementFile(t, currentPath)
			if got := before.info.Mode(); got != tt.installed {
				if got == tt.want {
					t.Skipf("filesystem did not retain the special bit in %v", tt.installed)
				}
				t.Fatalf("fixture mode = %v, want %v", got, tt.installed)
			}

			if err := replaceExecutable(t.Context(), currentPath, candidatePath, os.Lstat); err != nil {
				t.Fatal(err)
			}

			after := snapshotReplacementFile(t, currentPath)
			if string(after.content) != "new" {
				t.Fatalf("installed contents = %q, want new", after.content)
			}
			if got := after.info.Mode(); got != tt.want {
				t.Fatalf("installed mode = %#o, want %#o", got, tt.want)
			}
		})
	}
}

func TestReplaceExecutableRequiresInstalledPermissions(t *testing.T) {
	fixture := newReplacementFailureFixture(t)
	fixture.currentPath = filepath.Join(fixture.dir, "missing-tnnl")

	assertReplacementFailure(t, fixture, "stat current executable")
	if _, err := os.Stat(fixture.currentPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stat missing executable after update = %v, want file to remain absent", err)
	}
}
