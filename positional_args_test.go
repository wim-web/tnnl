package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testUnexpectedPositionalArgs(t *testing.T, binary string) {
	pluginDir := t.TempDir()
	// Leave evidence in the command's working directory if it reaches preflight.
	plugin := []byte("#!/bin/sh\n: > plugin-called\nexit 1\n")
	if err := os.WriteFile(filepath.Join(pluginDir, "session-manager-plugin"), plugin, 0o700); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"--", "extra"},
		{"version", "extra"},
		{"update", "extra"},
		{"exec", "pwd"},
		{"portforward", "--target-port", "8080", "extra"},
		{"remoteportforward", "--remote-port", "3306", "--host", "db.example", "extra"},
		{"exec", "make-input-file", "other.json"},
		{"portforward", "make-input-file", "other.json"},
		{"remoteportforward", "make-input-file", "other.json"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir := t.TempDir()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			command := exec.CommandContext(ctx, binary, args...)
			command.WaitDelay = time.Second
			command.Dir = dir
			command.Env = []string{
				"PATH=" + pluginDir,
				"HTTPS_PROXY=http://127.0.0.1:0", // Keep a regressed update command offline.
			}
			stdout, err := command.Output()
			var exitErr *exec.ExitError
			want := fmt.Sprintf("unknown command %q", args[len(args)-1])
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
				t.Errorf("tnnl %v returned %v, want exit code 1", args, err)
			} else if !strings.Contains(string(exitErr.Stderr), want) {
				t.Errorf("stderr = %q, want %q", exitErr.Stderr, want)
			}
			if len(stdout) != 0 {
				t.Errorf("unexpected stdout: %s", stdout)
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 0 {
				t.Errorf("invalid invocation created files: %v", entries)
			}
		})
	}
}
