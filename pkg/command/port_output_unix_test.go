//go:build unix

package command

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/wim-web/tnnl/internal/session_manager"
)

type portPipeSessionAPI struct{ fakeSessionAPI }

func (f *portPipeSessionAPI) TerminateSession(
	ctx context.Context, input *ssm.TerminateSessionInput, opts ...func(*ssm.Options),
) (*ssm.TerminateSessionOutput, error) {
	// The helper process has only one child after preflight, the running plugin.
	if pid, err := syscall.Wait4(-1, nil, syscall.WNOHANG, nil); !errors.Is(err, syscall.ECHILD) {
		f.terminateErr = fmt.Errorf("plugin still running or unreaped at TerminateSession: wait4 = %d, %v", pid, err)
	}
	return f.fakeSessionAPI.TerminateSession(ctx, input, opts...)
}

func TestPortForwardClosedStdout(t *testing.T) {
	if args := flag.Args(); len(args) == 2 && args[0] == "closed-stdout-child" {
		client := &portPipeSessionAPI{}
		client.startOutput = validStartSessionOutput()
		plugin, err := session_manager.Preflight(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		session, err := StartPortForwardSession(t.Context(), client, PortTarget{SSMTarget: portTarget}, portRegion, DocumentName(args[1]), nil)
		if err != nil {
			t.Fatal(err)
		}
		err = session.Run(t.Context(), plugin)
		fmt.Fprintln(os.Stderr, err)
		if input := client.terminateInput; input != nil {
			fmt.Fprintf(os.Stderr, "TerminateSession calls=%d id=%s\n", client.terminateCalls, aws.ToString(input.SessionId))
		}
		if !errors.Is(err, syscall.EPIPE) || client.terminateErr != nil {
			os.Exit(2)
		}
		os.Exit(1)
	}

	const opened = "Port 15432 opened for sessionId " + portSessionID + ".\n"
	installStartupPlugin(t, `trap 'echo "plugin stopped" >&2; exit 0' TERM
IFS= read -r trigger || exit 2
echo 'Connection accepted'
IFS= read -r hold`)
	t.Setenv("TNNL_TEST_PLUGIN_OUT", opened)
	for _, doc := range []DocumentName{PORT_FORWARD_DOCUMENT_NAME, REMOTE_PORT_FORWARD_DOCUMENT_NAME} {
		t.Run(string(doc), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPortForwardClosedStdout$", "--", "closed-stdout-child", string(doc))
			var stderr bytes.Buffer
			child.Stderr = &stderr
			child.WaitDelay = time.Second
			stdin, err := child.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer stdin.Close()
			stdout, err := child.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer stdout.Close()
			if err := child.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if child.ProcessState == nil {
					stdin.Close()
					child.Process.Kill()
					child.Wait()
				}
			}()
			if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != opened {
				t.Fatalf("listener announcement = %q, %v", line, err)
			}
			if err := stdout.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(stdin, "reader closed\n"); err != nil {
				t.Fatal(err)
			}
			err = child.Wait()
			var exit *exec.ExitError
			if ctx.Err() != nil || !errors.As(err, &exit) || exit.ExitCode() != 1 ||
				!strings.Contains(stderr.String(), "plugin stopped\n") ||
				!strings.Contains(stderr.String(), "TerminateSession calls=1 id="+portSessionID+"\n") {
				t.Fatalf("parent exit = %v, watchdog = %v, stderr = %q", err, ctx.Err(), &stderr)
			}
			t.Logf("parent exit = %v\n%s", err, &stderr)
		})
	}
}
