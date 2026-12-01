//go:build darwin || linux

package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/wim-web/tnnl/cmd"
)

func TestCLIInputStream(t *testing.T) {
	if args := flag.Args(); len(args) > 0 && args[0] == "input-stream-child" {
		root := cmd.NewRootCommand()
		root.SetArgs(args[1:])
		cobra.OnInitialize(func() { fmt.Println("ready") })
		os.Exit(runCLI(root))
	}

	for _, tt := range []struct {
		name  string
		args  []string
		stdin string
	}{
		{name: "FIFO without a writer", args: []string{"exec", "--wait=-1"}},
		{name: "partial JSON on stdin", args: []string{"portforward"}, stdin: `{"target_port_number":`},
		{name: "awaiting EOF on stdin", args: []string{"remoteportforward"}, stdin: `{}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := "/dev/stdin"
			if tt.stdin == "" {
				path = filepath.Join(t.TempDir(), "input.fifo")
				if err := syscall.Mkfifo(path, 0o600); err != nil {
					t.Fatal(err)
				}
			}

			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			args := append([]string{"-test.run=^TestCLIInputStream$", "--", "input-stream-child"}, tt.args...)
			child := exec.CommandContext(ctx, os.Args[0], append(args, "--input-file", path)...)
			var stderr bytes.Buffer
			child.Stderr = &stderr
			stdout, err := child.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			stdin, err := child.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := child.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if child.ProcessState == nil {
					child.Process.Kill()
					child.Wait()
				}
			}()
			if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "ready\n" {
				t.Fatalf("CLI startup = %q, %v", line, err)
			}
			if tt.stdin != "" {
				// More whitespace than the pipe can buffer ensures the CLI has begun reading.
				if _, err := fmt.Fprint(stdin, tt.stdin, strings.Repeat(" ", 2<<20)); err != nil {
					t.Fatal(err)
				}
			}
			if err := child.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			err = child.Wait()
			if ctx.Err() != nil {
				t.Fatal("CLI still waiting after SIGTERM")
			}
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(stderr.String(), context.Canceled.Error()) {
				t.Fatalf("CLI exit = %v, stderr = %q, want cancellation", err, &stderr)
			}
		})
	}

	t.Run("stdin writer closed before startup", func(t *testing.T) {
		for _, tt := range []struct {
			content string
			want    string
		}{
			{content: "", want: "EOF"},
			{content: `{"target_port_number":"invalid"}`, want: "target port must be a decimal integer"},
		} {
			reader, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			if _, err := writer.WriteString(tt.content); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCLIInputStream$", "--",
				"input-stream-child", "portforward", "--input-file", "/dev/stdin")
			child.Stdin = reader
			out, err := child.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), tt.want) {
				t.Fatalf("closed stdin %q: CLI exit = %v, output = %q, want %q", tt.content, err, out, tt.want)
			}
		}
	})
}
