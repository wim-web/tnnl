package cmd_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wim-web/tnnl/cmd"
)

func TestExecuteContextStartsWithFreshFlags(t *testing.T) {
	stdout, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	originalArgs, originalStdout := os.Args, os.Stdout
	t.Cleanup(func() {
		os.Args, os.Stdout = originalArgs, originalStdout
		stdout.Close()
	})
	os.Stdout = stdout

	for _, args := range [][]string{{"tnnl", "--version"}, {"tnnl"}} {
		os.Args = args
		if err := cmd.ExecuteContext(t.Context()); err != nil {
			t.Fatal(err)
		}
	}

	output, err := os.ReadFile(stdout.Name())
	if err != nil {
		t.Fatal(err)
	}
	version, help, _ := strings.Cut(string(output), "\n")
	if version != cmd.Version {
		t.Errorf("--version printed %q, want %q", version, cmd.Version)
	}
	if !strings.Contains(help, "Usage:") {
		t.Errorf("next invocation printed %q, want root help", help)
	}
}

func TestIndependentRootsDoNotShareVersionFlag(t *testing.T) {
	first, second := cmd.NewRootCommand(), cmd.NewRootCommand()
	first.SetArgs([]string{"--version"})
	first.SetOut(io.Discard)
	if err := first.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}

	var help bytes.Buffer
	second.SetArgs([]string{})
	second.SetOut(&help)
	if err := second.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(help.String(), "Usage:") {
		t.Errorf("second root printed %q, want root help", help.String())
	}
}

func TestIndependentRootsDoNotShareTemplateForceFlag(t *testing.T) {
	for _, parent := range []string{"exec", "portforward", "remoteportforward"} {
		t.Run(parent, func(t *testing.T) {
			first, second := cmd.NewRootCommand(), cmd.NewRootCommand()
			first.SetOut(io.Discard)
			second.SetOut(io.Discard)
			path := filepath.Join(t.TempDir(), "input.json")
			args := []string{parent, "make-input-file", "--output", path}

			first.SetArgs(append(args, "--force"))
			if err := first.ExecuteContext(t.Context()); err != nil {
				t.Fatal(err)
			}
			second.SetArgs(args)
			if err := second.ExecuteContext(t.Context()); !errors.Is(err, os.ErrExist) {
				t.Errorf("second root returned %v for an existing template, want os.ErrExist", err)
			}
		})
	}
}
