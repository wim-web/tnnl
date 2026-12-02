//go:build darwin || linux

package input

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestReadInputHighFD(t *testing.T) {
	// Leave room above the select limit for the input, writer and wake pipe.
	const needed = unix.FD_SETSIZE + 16
	var limit unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_NOFILE, &limit); err != nil {
		t.Fatal(err)
	}
	if limit.Max < needed {
		t.Skipf("need %d file descriptors, hard limit is %d", needed, limit.Max)
	}
	if limit.Cur < needed {
		raised := limit
		raised.Cur = needed
		if err := unix.Setrlimit(unix.RLIMIT_NOFILE, &raised); err != nil {
			t.Skipf("cannot raise the soft file descriptor limit to %d: %v", needed, err)
		}
		defer func() {
			if err := unix.Setrlimit(unix.RLIMIT_NOFILE, &limit); err != nil {
				t.Error(err)
			}
		}()
	}
	for {
		file, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if file.Fd() >= unix.FD_SETSIZE {
			break
		}
	}

	t.Run("pipe", func(t *testing.T) {
		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		defer writer.Close()
		if _, err := writer.WriteString(`{"command":"sh"}`); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		var got ExecInput
		if err := ReadInputFile(ctx, &got, fmt.Sprintf("/dev/fd/%d", reader.Fd())); err != nil || got.Cmd != "sh" {
			t.Fatalf("read pipe = %q, %v, want sh", got.Cmd, err)
		}
	})
	t.Run("FIFO", TestReadInputFIFO)
}
