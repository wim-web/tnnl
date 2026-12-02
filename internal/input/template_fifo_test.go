//go:build darwin || linux

package input

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestMakeInputFileRefusesFIFOWithoutReader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "output.fifo")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- MakeInputFile(ExecInput{Cmd: "sh"}, path, true) }()

	select {
	case err := <-result:
		if err == nil {
			t.Fatal("forced template creation succeeded on a FIFO")
		}
	case <-time.After(2 * time.Second):
		// Release the writer so a regression doesn't leave a blocked goroutine.
		r, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		<-result
		t.Fatal("forced template creation waited for a FIFO reader")
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("output FIFO after refusal = %v, %v", info, err)
	}
}

func TestMakeInputFileDoesNotWriteToConnectedFIFO(t *testing.T) {
	path := filepath.Join(t.TempDir(), "output.fifo")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	reader, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	alias := path + ".link"
	if err := os.Symlink(path, alias); err != nil {
		t.Fatal(err)
	}
	for _, dest := range []string{path, alias} {
		if err := MakeInputFile(ExecInput{Cmd: "sh"}, dest, true); err == nil {
			t.Fatalf("forced template creation succeeded at %q", dest)
		}
		var b [1]byte
		if n, err := syscall.Read(int(reader.Fd()), b[:]); n != 0 || err != nil {
			t.Fatalf("read after refusal at %q = %d bytes, %v, want empty FIFO", dest, n, err)
		}
	}
}
