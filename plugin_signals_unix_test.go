//go:build unix

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/wim-web/tnnl/cmd"
	"github.com/wim-web/tnnl/internal/session_manager"
)

func TestInteractivePluginSignals(t *testing.T) {
	if os.Getenv("TNNL_TEST_SIGNAL_COMMAND") == "1" {
		root := cmd.NewRootCommand()
		root.AddCommand(&cobra.Command{
			Use: "local-session",
			RunE: func(c *cobra.Command, _ []string) error {
				if os.Getenv("TNNL_TEST_SIGNAL_MODE") == "before-plugin" {
					fmt.Fprintln(os.Stdout, "ready")
					<-c.Context().Done()
					return c.Context().Err()
				}
				plugin, err := session_manager.Preflight(c.Context())
				if err != nil {
					return err
				}
				return plugin.Run(c.Context(), session_manager.Invocation{
					Response: session_manager.SessionResponse{
						SessionID: "local", StreamURL: "wss://example.invalid", TokenValue: "fixture",
					},
					Region: "test-region", Target: "local",
				})
			},
		})
		root.SetArgs([]string{"local-session"})
		os.Exit(runCLI(root))
	}

	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("the PTY fixture requires Python 3")
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{
		"interrupt", "raw", "terminate", "force", "before-plugin", "background",
		"redirected", "background-redirected", "lose-foreground", "gain-foreground",
	} {
		t.Run(mode, func(t *testing.T) {
			driver := exec.CommandContext(t.Context(), python, "-I", "testdata/plugin_signals.py", binary, mode, t.TempDir())
			driver.Env = []string{"PATH=" + filepath.Dir(python) + ":/usr/bin:/bin", "GORACE=atexit_sleep_ms=0"}
			driver.WaitDelay = time.Second
			if output, err := driver.CombinedOutput(); err != nil {
				t.Fatalf("PTY session: %v\n%s", err, output)
			}
		})
	}
}
