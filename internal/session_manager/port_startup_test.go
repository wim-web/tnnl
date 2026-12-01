package session_manager

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestPortForwardReleasesOutputFile(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	const opened = "Port 49152 opened for sessionId test-session."
	cmd := exec.CommandContext(ctx, "/bin/echo", opened)
	cmd.Stdout = writer
	if err := runPortForward(cmd, cancel, "test-session", "", time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close caller's output: %v", err)
	}
	if err := reader.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if data, err := io.ReadAll(reader); err != nil || string(data) != opened+"\n" {
		t.Errorf("read forwarded output to EOF = %q, %v", data, err)
	}
}

func TestPortForwardOutputWriteFailure(t *testing.T) {
	watchdog, stop := context.WithTimeout(t.Context(), 3*time.Second)
	defer stop()
	ctx, cancel := context.WithCancel(watchdog)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", `printf 'Port 49152 opened for sessionId test-session.\n'; exec /bin/sleep 30`)
	reader, writer := io.Pipe()
	defer writer.Close()
	writeErr := errors.New("output reader stopped")
	reader.CloseWithError(writeErr)
	cmd.Stdout = writer

	err := runPortForward(cmd, cancel, "test-session", "", time.Minute)
	if watchdog.Err() != nil || !errors.Is(err, writeErr) {
		t.Fatalf("run error = %v, watchdog = %v, want forwarding error %q before watchdog", err, watchdog.Err(), writeErr)
	}
}

func TestPortForwardStartupDeadline(t *testing.T) {
	const banner = "\nStarting session with SessionId: test-session\n"
	const opened = "Port 49152 opened for sessionId test-session.\r\n"
	for _, tt := range []struct {
		name        string
		script      string
		wantOutput  string
		wantTimeout bool
	}{
		{
			name:        "plugin stalls before listening",
			script:      `printf '\nStarting session with SessionId: test-session\n'; exec /bin/sleep 30`,
			wantOutput:  banner,
			wantTimeout: true,
		},
		{
			name: "listener outlives startup deadline",
			script: `printf '\nStarting session with SessionId: test-session\nPort 49152'
/bin/sleep 0.05
printf ' opened for sessionId test-session.\r\n'
exec /bin/sleep 2`,
			wantOutput: banner + opened,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			watchdog, stop := context.WithTimeout(t.Context(), 8*time.Second)
			defer stop()
			ctx, cancel := context.WithCancel(watchdog)
			defer cancel()
			cmd := exec.CommandContext(ctx, "/bin/sh", "-c", tt.script)
			var output bytes.Buffer
			cmd.Stdout = &output
			err := runPortForward(cmd, cancel, "test-session", "", time.Second)
			if watchdog.Err() != nil {
				t.Fatal("caller watchdog expired")
			}
			if errors.Is(err, context.DeadlineExceeded) != tt.wantTimeout || (!tt.wantTimeout && err != nil) {
				t.Errorf("run error = %v, want startup timeout %t", err, tt.wantTimeout)
			}
			if got := output.String(); got != tt.wantOutput {
				t.Errorf("stdout = %q, want %q", got, tt.wantOutput)
			}
		})
	}
}
