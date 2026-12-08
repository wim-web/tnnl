package command

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/wim-web/tnnl/internal/session_manager"
)

func TestPortForwardPluginStartup(t *testing.T) {
	const banner = "\nStarting session with SessionId: " + portSessionID + "\n"
	const opened = "Port 15432 opened for sessionId " + portSessionID + ".\n"
	const ended = "\nExiting session with sessionId: " + portSessionID + ".\n"
	plugin := installStartupPlugin(t, "")
	tests := []struct {
		name      string
		localPort string
		stdout    string
		stderr    string
		wantError bool
	}{
		{"zero-exit connection failure", "15432", banner + "Unable to establish session connection: test connection closed\n", "", true},
		{"no listener announcement", "", banner + ended, "", true},
		{"different session", "", banner + "Port 15432 opened for sessionId another-session.\n", "", true},
		{"different requested port", "15433", banner + opened, "", true},
		{"port zero", "0", banner + "Port 0 opened for sessionId " + portSessionID + ".\n", "", true},
		{"stderr only", "15432", banner, opened, true},
		{"basic listener", "015432", banner + opened + ended, "local stderr\n", false},
		{"multiplexed listener with automatic port", "", banner + opened + "Waiting for connections...\n" + ended, "", false},
		{"port zero requests automatic allocation", "0", banner + opened + ended, "", false},
	}
	for _, doc := range []DocumentName{PORT_FORWARD_DOCUMENT_NAME, REMOTE_PORT_FORWARD_DOCUMENT_NAME} {
		for _, tt := range tests {
			t.Run(string(doc)+"/"+tt.name, func(t *testing.T) {
				t.Setenv("TNNL_TEST_PLUGIN_OUT", tt.stdout)
				t.Setenv("TNNL_TEST_PLUGIN_ERR", tt.stderr)
				capturePluginOutput(t, tt.stdout, tt.stderr)
				client := &fakeSessionAPI{startOutput: validStartSessionOutput()}
				params := map[string][]string{"portNumber": {"5432"}}
				if tt.localPort != "" {
					params["localPortNumber"] = []string{tt.localPort}
				}
				if doc == REMOTE_PORT_FORWARD_DOCUMENT_NAME {
					params["host"] = []string{"db.example"}
				}
				session, err := StartPortForwardSession(t.Context(), client, PortTarget{SSMTarget: portTarget}, portRegion, doc, params)
				if err != nil {
					t.Fatal(err)
				}

				err = session.Run(t.Context(), plugin)
				if (err != nil) != tt.wantError {
					t.Errorf("Run() error = %v, want error %t", err, tt.wantError)
				}
				if tt.wantError {
					assertPortSessionTerminated(t, client)
				} else if client.terminateCalls != 0 {
					t.Errorf("TerminateSession calls = %d, want 0", client.terminateCalls)
				}
			})
		}
	}
}

func TestPortForwardPluginExpiryTerminatesSession(t *testing.T) {
	plugin := installStartupPlugin(t, "")
	for _, output := range []string{
		"Unable to establish session connection: Session creation timed out.\n",
		"Session: " + portSessionID + " timed out.\n",
		"Port 15432 opened for sessionId " + portSessionID + ".\nSession: " + portSessionID + " timed out.\n",
	} {
		t.Setenv("TNNL_TEST_PLUGIN_OUT", output)
		client := &fakeSessionAPI{startOutput: validStartSessionOutput()}
		session, err := StartPortForwardSession(t.Context(), client, PortTarget{SSMTarget: portTarget}, portRegion, REMOTE_PORT_FORWARD_DOCUMENT_NAME, nil)
		if err != nil {
			t.Fatal(err)
		}
		err = session.Run(t.Context(), plugin)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("expiry %q: Run() error = %v, want deadline exceeded", output, err)
		}
		assertPortSessionTerminated(t, client)
	}
}

func TestPortForwardPluginCallerDeadlineTerminatesSession(t *testing.T) {
	plugin := installStartupPlugin(t, "exec /bin/sleep 30")
	const banner = "\nStarting session with SessionId: " + portSessionID + "\n"
	t.Setenv("TNNL_TEST_PLUGIN_OUT", banner)
	capturePluginOutput(t, banner, "")
	client := &fakeSessionAPI{startOutput: validStartSessionOutput()}
	session, err := StartPortForwardSession(t.Context(), client, PortTarget{SSMTarget: portTarget}, portRegion, PORT_FORWARD_DOCUMENT_NAME, nil)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := session.Run(ctx, plugin); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Run() error = %v, want deadline exceeded", err)
	}
	assertPortSessionTerminated(t, client)
}

func assertPortSessionTerminated(t *testing.T, client *fakeSessionAPI) {
	t.Helper()
	if client.terminateCalls != 1 || client.terminateInput == nil || aws.ToString(client.terminateInput.SessionId) != portSessionID {
		t.Errorf("TerminateSession calls = %d, input = %v, want one call for %q", client.terminateCalls, client.terminateInput, portSessionID)
	}
}

func TestExecPluginLeavesRemoteDiagnosticsOnUserStreams(t *testing.T) {
	const banner = "\nStarting session with SessionId: " + execSessionID + "\n"
	const remoteOutput = "Unable to establish session connection: test connection closed\n" +
		"Session: " + execSessionID + " timed out.\n\x00no trailing newline"
	const stderr = "Cannot perform start session: ordinary program output\n"
	plugin := installStartupPlugin(t, "exec /bin/cat")
	t.Setenv("TNNL_TEST_PLUGIN_OUT", banner)
	t.Setenv("TNNL_TEST_PLUGIN_ERR", stderr)
	capturePluginOutput(t, banner+remoteOutput, stderr)
	input, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	originalStdin := os.Stdin
	os.Stdin = input
	t.Cleanup(func() {
		os.Stdin = originalStdin
		input.Close()
	})
	if _, err := io.WriteString(w, remoteOutput); err != nil {
		t.Fatal(err)
	}
	w.Close()

	client := &fakeSessionAPI{}
	ecsClient := &fakeExecSessionAPI{executeOutput: validExecuteCommandOutput(), describeOutput: validDescribeTasksOutput()}
	session, err := StartExecSession(t.Context(), ecsClient, client, validExecTarget(), "cat", portRegion)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Run(t.Context(), plugin); err != nil {
		t.Fatal(err)
	}
	if client.terminateCalls != 0 {
		t.Fatalf("TerminateSession calls = %d, want 0", client.terminateCalls)
	}
}

// The double uses the plugin's stdout protocol and opens no network sockets.
func installStartupPlugin(t *testing.T, command string) session_manager.Plugin {
	t.Helper()
	dir := t.TempDir()
	const script = `#!/bin/sh
if [ "$1" = "--version" ]; then
	printf '1.2.889.0\n'
	exit 0
fi
printf '%s' "$TNNL_TEST_PLUGIN_OUT"
printf '%s' "$TNNL_TEST_PLUGIN_ERR" >&2
`
	if err := os.WriteFile(filepath.Join(dir, session_manager.CommandName), []byte(script+command+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("TNNL_TEST_PLUGIN_OUT", "")
	t.Setenv("TNNL_TEST_PLUGIN_ERR", "")
	plugin, err := session_manager.Preflight(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return plugin
}

func capturePluginOutput(t *testing.T, stdout, stderr string) {
	t.Helper()
	dir := t.TempDir()
	originalStdout, originalStderr := os.Stdout, os.Stderr
	capture := func(name, want string) *os.File {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			f.Close()
			got, err := os.ReadFile(f.Name())
			if err != nil || string(got) != want {
				t.Errorf("%s = %q, error = %v, want %q", name, got, err, want)
			}
		})
		return f
	}
	os.Stdout, os.Stderr = capture("stdout", stdout), capture("stderr", stderr)
	t.Cleanup(func() { os.Stdout, os.Stderr = originalStdout, originalStderr })
}
