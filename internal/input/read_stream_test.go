//go:build darwin || linux

package input

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestReadInputFIFO(t *testing.T) {
	for _, tt := range []struct {
		name    string
		content string
		cancel  bool
		want    ExecInput
		wantErr error
	}{
		{name: "writer supplies JSON and closes", content: `{"command":"sh"}`, want: ExecInput{Cmd: "sh"}},
		{name: "writer closes without data", wantErr: io.EOF},
		{name: "cancel with writer still open", content: `{"command":`, cancel: true, wantErr: context.Canceled},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "input.fifo")
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var got ExecInput
			done := make(chan error, 1)
			go func() { done <- ReadInputFile(ctx, &got, path) }()

			var writer *os.File
			for {
				var err error
				writer, err = os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0)
				if err == nil {
					break
				}
				if !errors.Is(err, syscall.ENXIO) {
					t.Fatal(err)
				}
				select {
				case err := <-done:
					t.Fatalf("reader returned before writer connected: %v", err)
				case <-ctx.Done():
					t.Fatal("FIFO reader did not open")
				case <-time.After(time.Millisecond):
				}
			}
			defer writer.Close()
			if _, err := writer.WriteString(tt.content); err != nil {
				t.Fatal(err)
			}
			if tt.cancel {
				cancel()
			} else if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if !errors.Is(err, tt.wantErr) || got != tt.want {
					t.Fatalf("read = %#v, %v, want %#v, %v", got, err, tt.want, tt.wantErr)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("FIFO reader did not return")
			}
			w, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0)
			if err == nil {
				w.Close()
			}
			if !errors.Is(err, syscall.ENXIO) {
				t.Fatalf("open writer after read = %v, want no reader", err)
			}
		})
	}
}
