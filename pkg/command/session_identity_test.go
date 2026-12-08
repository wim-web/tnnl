package command

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/wim-web/tnnl/internal/session_manager"
)

func TestRemoteSessionUsesAWSIssuedID(t *testing.T) {
	dir := t.TempDir()
	const script = `#!/bin/sh
if [ "$1" = "--version" ]; then
    echo '1.2.0.0'
    exit 0
fi
printf '%s\n%s' "$1" "$2" > "$TNNL_TEST_PLUGIN_ARGS"
exit 1
`
	if err := os.WriteFile(filepath.Join(dir, session_manager.CommandName), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("AWS_PROFILE", "test")
	t.Setenv("AWS_ENDPOINT_URL_SSM", "https://ssm.example.invalid")
	plugin, err := session_manager.Preflight(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	t.Run("exec", func(t *testing.T) {
		ecs := &fakeExecSessionAPI{
			executeOutput:  validExecuteCommandOutput(),
			describeOutput: validDescribeTasksOutput(),
		}
		awsID := aws.ToString(ecs.executeOutput.Session.SessionId)
		ssm := &fakeSessionAPI{}
		session, err := StartExecSession(t.Context(), ecs, ssm, validExecTarget(), "pwd", portRegion)
		if err != nil {
			t.Fatal(err)
		}
		checkSessionIDsAfterEdit(t, session, plugin, ssm, awsID)
	})
	t.Run("port-forward", func(t *testing.T) {
		ssm := &fakeSessionAPI{startOutput: validStartSessionOutput()}
		awsID := aws.ToString(ssm.startOutput.SessionId)
		params := map[string][]string{"portNumber": {"5432"}, "localPortNumber": {"15432"}}
		session, err := StartPortForwardSession(
			t.Context(), ssm, PortTarget{SSMTarget: portTarget}, portRegion, PORT_FORWARD_DOCUMENT_NAME, params,
		)
		if err != nil {
			t.Fatal(err)
		}
		checkSessionIDsAfterEdit(t, session, plugin, ssm, awsID)
	})
}

func checkSessionIDsAfterEdit(t *testing.T, session RemoteSession, plugin session_manager.Plugin, ssm *fakeSessionAPI, awsID string) {
	t.Helper()
	session.ID = "edited-display-id"
	session.Invocation.Response.SessionID = "edited-invocation-id"
	const region = "eu-west-1"
	session.Invocation.Region = region

	argsFile := filepath.Join(t.TempDir(), "args")
	t.Setenv("TNNL_TEST_PLUGIN_ARGS", argsFile)
	if err := session.Run(t.Context(), plugin); err == nil {
		t.Fatal("Run succeeded after the plugin exited with failure")
	}
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	responseArg, regionArg, ok := strings.Cut(string(args), "\n")
	if !ok || regionArg != region {
		t.Fatalf("plugin region = %q, want %q", regionArg, region)
	}
	var response map[string]string
	if err := json.Unmarshal([]byte(responseArg), &response); err != nil {
		t.Fatal(err)
	}
	if ssm.terminateCalls != 1 {
		t.Fatalf("TerminateSession calls = %d, want 1", ssm.terminateCalls)
	}
	pluginID := response["SessionId"]
	cleanupID := aws.ToString(ssm.terminateInput.SessionId)
	if pluginID != awsID || cleanupID != awsID {
		t.Fatalf("plugin ID = %q, cleanup ID = %q, want AWS ID %q for both", pluginID, cleanupID, awsID)
	}
}
