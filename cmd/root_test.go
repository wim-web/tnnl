package cmd

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
)

func TestExecuteContextPropagatesCancellation(t *testing.T) {
	var stdout, stderr bytes.Buffer
	root := newTestRoot([]string{"wait-for-cancellation"}, &stdout, &stderr)

	started := make(chan struct{})
	waitForCancellation := &cobra.Command{
		Use: "wait-for-cancellation",
		RunE: func(cmd *cobra.Command, args []string) error {
			close(started)
			<-cmd.Context().Done()

			return cmd.Context().Err()
		},
	}
	root.AddCommand(waitForCancellation)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	result := make(chan error, 1)
	go func() {
		result <- root.ExecuteContext(ctx)
	}()

	select {
	case <-started:
	case <-time.After(time.Second):
		cancel()
		select {
		case <-result:
		case <-time.After(time.Second):
		}
		t.Fatal("child command did not start before the deadline")
	}

	cancel()

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("ExecuteContext() error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("ExecuteContext() did not return after cancellation")
	}
}

func TestExecuteContextReturnsChildErrorSilently(t *testing.T) {
	var stdout, stderr bytes.Buffer
	root := newTestRoot([]string{"fail"}, &stdout, &stderr)

	wantErr := errors.New("child failure")
	failingChild := &cobra.Command{
		Use: "fail",
		RunE: func(cmd *cobra.Command, args []string) error {
			return wantErr
		},
	}
	root.AddCommand(failingChild)

	err := root.ExecuteContext(context.Background())
	if !errors.Is(err, wantErr) {
		t.Fatalf("ExecuteContext() error = %v, want %v", err, wantErr)
	}
	if got := stderr.String(); got != "" {
		t.Errorf("root error output = %q, want empty output", got)
	}
	if got := stdout.String() + stderr.String(); strings.Contains(got, "Usage:") {
		t.Errorf("root output contains usage for an operational error: %q", got)
	}
}

func TestRootCommandMetadataAndFlags(t *testing.T) {
	root := NewRootCommand()

	if strings.TrimSpace(root.Short) == "" {
		t.Error("root.Short is empty")
	}
	if strings.TrimSpace(root.Long) == "" {
		t.Error("root.Long is empty")
	}

	description := root.Short + "\n" + root.Long
	for _, want := range []string{
		"AWS Systems Manager Session Manager",
		"ECS Exec",
		"port forwarding",
	} {
		if !strings.Contains(description, want) {
			t.Errorf("root description = %q, want it to contain %q", description, want)
		}
	}

	versionFlag := root.Flags().Lookup("version")
	if versionFlag == nil {
		t.Fatal("root --version flag is missing")
	}
	if versionFlag.Shorthand != "v" {
		t.Errorf("root --version shorthand = %q, want %q", versionFlag.Shorthand, "v")
	}

	for _, name := range []string{"profile", "region", "cluster", "service"} {
		if flag := root.Flags().Lookup(name); flag != nil {
			t.Errorf("root unexpectedly defines --%s", name)
		}
		if flag := root.PersistentFlags().Lookup(name); flag != nil {
			t.Errorf("root unexpectedly defines persistent --%s", name)
		}
	}
}

func TestRootHelpDocumentsAWSSetup(t *testing.T) {
	assertHelpContains(t, NewRootCommand(),
		"AWS SDK default configuration chain",
		"AWS_PROFILE",
		"AWS_REGION",
		"`aws-vault exec NAME -- tnnl ...`",
		"session-manager-plugin",
		"PATH",
	)
}

func TestVersionCommandsWriteIdenticalOutput(t *testing.T) {
	originalVersion := Version
	Version = "1.2.3"
	t.Cleanup(func() { Version = originalVersion })

	tests := []struct {
		name string
		args []string
	}{
		{name: "subcommand", args: []string{"version"}},
		{name: "flag", args: []string{"--version"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			root := newTestRoot(tt.args, &stdout, &stderr)

			if err := root.ExecuteContext(context.Background()); err != nil {
				t.Fatalf("ExecuteContext() error = %v", err)
			}
			if got, want := stdout.String(), Version+"\n"; got != want {
				t.Errorf("version output = %q, want %q", got, want)
			}
			if got := stderr.String(); got != "" {
				t.Errorf("version error output = %q, want empty output", got)
			}
		})
	}
}

func TestVersionCommandsReturnWriteErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "subcommand", args: []string{"version"}},
		{name: "flag", args: []string{"--version"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantErr := errors.New("write failure")
			root := newTestRoot(tt.args, failingWriter{err: wantErr}, io.Discard)

			err := root.ExecuteContext(context.Background())
			if !errors.Is(err, wantErr) {
				t.Fatalf("ExecuteContext() error = %v, want %v", err, wantErr)
			}
			if !strings.Contains(err.Error(), "write version") {
				t.Errorf("ExecuteContext() error = %q, want version write context", err)
			}
		})
	}
}

func newTestRoot(args []string, stdout, stderr io.Writer) *cobra.Command {
	root := NewRootCommand()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	return root
}

func assertHelpContains(t *testing.T, command *cobra.Command, values ...string) {
	t.Helper()

	var output bytes.Buffer
	command.SetOut(&output)
	command.SetErr(&output)
	if err := command.Help(); err != nil {
		t.Fatal(err)
	}
	for _, value := range values {
		if !strings.Contains(output.String(), value) {
			t.Errorf("help does not contain %q:\n%s", value, output.String())
		}
	}
}

type failingWriter struct {
	err error
}

func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}
