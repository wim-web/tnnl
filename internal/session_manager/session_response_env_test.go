package session_manager

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

const (
	helperModeResponseTransport = "response-transport"
	helperVersionStdoutEnv      = "SESSION_MANAGER_HELPER_VERSION_STDOUT"
	helperVersionStderrEnv      = "SESSION_MANAGER_HELPER_VERSION_STDERR"
	helperResponseTransportEnv  = "SESSION_MANAGER_HELPER_RESPONSE_TRANSPORT"
)

func TestPluginSessionResponseTransport(t *testing.T) {
	installPreflightHelper(t, helperModeResponseTransport)
	const inherited = "inherited fixture value"
	t.Setenv("AWS_SSM_START_SESSION_RESPONSE", inherited)
	t.Setenv("AWS_PROFILE", "fixture-profile")

	for _, tt := range []struct{ name, stdout, stderr, transport string }{
		{"older release", "1.2.99.9", "", "argv"},
		{"last legacy release", "1.2.497.0", "", "argv"},
		{"implicit zero build", "1.2.497", "", "argv"},
		{"next build", "1.2.497.1", "fixture diagnostic", "env"},
		{"newer patch", "1.2.1000", "", "env"},
		{"newer major", "2", "", "env"},
		{"whitespace and leading zeros", " 01.2. 0497.001\r\n", "", "env"},
		{"large decimal component", "1.2.18446744073709551616.0", "", "env"},
		{"unrecognized version", "2.0.0-preview", "", "argv"},
		{"extra component", "2.0.0.0.0", "", "argv"},
		{"legacy version on stderr", "", "1.2.497.0", "argv"},
		{"newer version on stderr", "", "1.2.498.0", "env"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(helperVersionStdoutEnv, tt.stdout)
			t.Setenv(helperVersionStderrEnv, tt.stderr)
			plugin, err := Preflight(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv(helperVersionStdoutEnv, "")
			t.Setenv(helperVersionStderrEnv, "")
			t.Setenv(helperResponseTransportEnv, tt.transport)
			invocation := validInvocation()
			invocation.SSMBaseEndpoint = "https://ssm.example"
			if err := plugin.Run(t.Context(), invocation); err != nil {
				t.Fatal(err)
			}
			if os.Getenv("AWS_SSM_START_SESSION_RESPONSE") != inherited {
				t.Fatal("launch changed the parent's session response environment")
			}
		})
	}
}

func TestPluginVersionProbeKeepsStderrOnFailure(t *testing.T) {
	installPreflightHelper(t, helperModeResponseTransport)
	t.Setenv(helperVersionStdoutEnv, "")
	t.Setenv(helperVersionStderrEnv, "")
	_, err := Preflight(t.Context())
	if err == nil || !strings.Contains(err.Error(), "fixture version unavailable") {
		t.Fatal("missing version probe failure diagnostic")
	}
}

func checkResponseTransport() error {
	const responseName = "AWS_SSM_START_SESSION_RESPONSE"
	args := os.Args[1:]
	response, hasEnv := os.LookupEnv(responseName)
	if slices.Equal(args, []string{"--version"}) {
		if hasEnv {
			return errors.New("version probe inherited the session response")
		}
		stdout, stderr := os.Getenv(helperVersionStdoutEnv), os.Getenv(helperVersionStderrEnv)
		if stdout == "" && stderr == "" {
			return errors.New("fixture version unavailable")
		}
		fmt.Fprint(os.Stdout, stdout)
		fmt.Fprint(os.Stderr, stderr)
		return nil
	}

	invocation := validInvocation()
	if len(args) != 6 || args[1] != invocation.Region || args[2] != "StartSession" ||
		args[3] != "" || os.Getenv("AWS_PROFILE") != "fixture-profile" || args[5] != "https://ssm.example" {
		return errors.New("unexpected plugin arguments")
	}
	var request map[string]string
	if err := json.Unmarshal([]byte(args[4]), &request); err != nil || request["Target"] != invocation.Target {
		return errors.New("unexpected plugin target")
	}
	if os.Getenv(helperResponseTransportEnv) == "env" {
		for _, arg := range args {
			if strings.Contains(arg, invocation.Response.TokenValue) {
				return errors.New("session token present in plugin arguments")
			}
		}
		if args[0] != responseName || !hasEnv {
			return errors.New("expected session response in the named environment variable")
		}
	} else {
		if hasEnv {
			return errors.New("legacy plugin inherited the session response environment variable")
		}
		response = args[0]
	}
	var got SessionResponse
	if err := json.Unmarshal([]byte(response), &got); err != nil || got != invocation.Response {
		return errors.New("plugin received an incorrect session response")
	}
	return nil
}
