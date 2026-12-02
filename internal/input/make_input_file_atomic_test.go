//go:build unix

package input

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"testing"
)

func TestMakeInputFileWriteFailure(t *testing.T) {
	const fixtureDir = "TNNL_TEST_LIMITED_TEMPLATE_DIR"
	if dir := os.Getenv(fixtureDir); dir != "" {
		// Limit only the child so the parent can retry a full-size write.
		signal.Ignore(syscall.SIGXFSZ)
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 8, Max: 8}); err != nil {
			t.Fatal(err)
		}
		if err := MakeInputFile(ExecInput{Cmd: "sh"}, filepath.Join(dir, "existing.json"), false); !errors.Is(err, fs.ErrExist) {
			t.Errorf("refusing an existing template: got %v, want fs.ErrExist", err)
		}
		for _, tc := range []struct {
			name  string
			force bool
		}{{"existing.json", true}, {"new.json", false}} {
			err := MakeInputFile(ExecInput{Cmd: "sh"}, filepath.Join(dir, tc.name), tc.force)
			if tc.force && !supportsTemplateReplacement {
				if !errors.Is(err, errors.ErrUnsupported) {
					t.Errorf("forced replacement on this platform = %v, want unsupported", err)
				}
				continue
			}
			if !errors.Is(err, syscall.EFBIG) && !errors.Is(err, io.ErrShortWrite) {
				t.Errorf("limited write to %s: got %v, want file size limit or short write", tc.name, err)
			}
		}
		return
	}

	dir := t.TempDir()
	const original = `{"command":"keep the original"}`
	existing := filepath.Join(dir, "existing.json")
	writeFixture(t, existing, []byte(original))
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), executable, "-test.run=^TestMakeInputFileWriteFailure$")
	cmd.Env = []string{fixtureDir + "=" + dir}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("file size limit subprocess: %v\n%s", err, output)
	}

	data, err := os.ReadFile(existing)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != original {
		t.Errorf("existing file after failed replacement = %q, want %q", data, original)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "existing.json" {
		t.Errorf("directory after write failures = %v, want only existing.json", entries)
	}
	path := filepath.Join(dir, "new.json")
	want := ExecInput{Cmd: "retry"}
	if err := MakeInputFile(want, path, false); err != nil {
		t.Fatalf("retry without force: %v", err)
	}
	var got ExecInput
	if err := ReadInputFile(t.Context(), &got, path); err != nil || got != want {
		t.Fatalf("read template after retry = %+v, %v, want %+v", got, err, want)
	}
}

func TestMakeInputFileConcurrentCreate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "template.json")
	start := make(chan struct{})
	var writers sync.WaitGroup
	var results [8]error
	for i := range results {
		writers.Go(func() {
			<-start
			results[i] = MakeInputFile(i, path, false)
		})
	}
	close(start)
	writers.Wait()

	winner := -1
	for i, err := range results {
		switch {
		case err == nil:
			if winner != -1 {
				t.Fatalf("writers %d and %d both succeeded", winner, i)
			}
			winner = i
		case !errors.Is(err, fs.ErrExist):
			t.Fatalf("writer %d: got %v, want fs.ErrExist", i, err)
		}
	}
	if winner == -1 {
		t.Fatal("all writers failed to create the template")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != strconv.Itoa(winner)+"\n" {
		t.Fatalf("read template = %q, %v, want winning writer %d", data, err, winner)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("directory after concurrent creation = %v, %v, want only template.json", entries, err)
	}
}

func TestMakeInputFileForceReplacesOnlyTheNamedFile(t *testing.T) {
	if !supportsTemplateReplacement {
		t.Skip("no atomic replacement of existing templates on this platform")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "template.json")
	alias := filepath.Join(dir, "original.json")
	const original = `{"command":"keep this copy"}`
	writeFixture(t, path, []byte(original))
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, alias); err != nil {
		t.Fatal(err)
	}

	if err := MakeInputFile(ExecInput{Cmd: "sh"}, path, true); err != nil {
		t.Fatal(err)
	}
	var got ExecInput
	if err := ReadInputFile(t.Context(), &got, path); err != nil || got.Cmd != "sh" {
		t.Fatalf("read replacement = %+v, %v, want command sh", got, err)
	}
	data, err := os.ReadFile(alias)
	if err != nil || string(data) != original {
		t.Errorf("other hard link after replacement = %q, %v, want %q", data, err, original)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o640 {
		t.Errorf("replacement permissions = %o, want 640", got)
	}
}
