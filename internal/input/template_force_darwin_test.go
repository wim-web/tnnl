package input

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func chmodTemplateFixture(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("/bin/chmod", args...).CombinedOutput(); err != nil {
		t.Fatalf("chmod %v: %v: %s", args, err, out)
	}
}

func TestTemplateForceDarwinACL(t *testing.T) {
	acl := func(t *testing.T, path string) string {
		t.Helper()
		out, err := exec.Command("/bin/ls", "-lde", path).Output()
		if err != nil {
			t.Fatal(err)
		}
		_, entries, _ := strings.Cut(string(out), "\n")
		return entries
	}
	for _, extended := range []bool{true, false} {
		name := "remove inherited ACL"
		if extended {
			name = "preserve deny and allow entries"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "template.json")
			writeFixture(t, path, []byte("original"))
			if extended {
				chmodTemplateFixture(t, "+a", "everyone deny execute", path)
				chmodTemplateFixture(t, "+a", "everyone allow readattr", path)
			}
			// New files in this directory now receive a different ACL.
			chmodTemplateFixture(t, "+a", "everyone allow execute,file_inherit,only_inherit", dir)
			before := acl(t, path)
			if extended && !strings.Contains(before, "deny execute") {
				t.Fatalf("fixture ACL = %q", before)
			}
			if err := MakeInputFile("new", path, true); err != nil {
				t.Fatal(err)
			}
			if got := acl(t, path); got != before {
				t.Errorf("replacement ACL = %q, want %q", got, before)
			}
		})
	}
}

func TestTemplateForceDarwinACLControlsWrite(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can override file access")
	}
	path := filepath.Join(t.TempDir(), "template.json")
	writeFixture(t, path, []byte("original"))
	chmodTemplateFixture(t, "+a", "everyone deny write", path)
	if err := MakeInputFile("new", path, true); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("force with deny-write ACL = %v, want permission denied", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "original" {
		t.Fatalf("contents after deny-write ACL = %q, %v", got, err)
	}
	chmodTemplateFixture(t, "-N", path)
	chmodTemplateFixture(t, "444", path)
	chmodTemplateFixture(t, "+a", "everyone allow write", path)
	if err := MakeInputFile("new", path, true); err != nil {
		t.Fatalf("force with allow-write ACL and mode 0444: %v", err)
	}
}
