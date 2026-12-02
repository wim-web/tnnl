package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func testCLIInputFileValidation(t *testing.T, binary string) {
	const file = "--input-file=input.json"
	const preflight = "session-manager-plugin is required"
	const emptyPath = "file name must not be empty"
	tests := []struct {
		name string
		json string
		args []string
		want string
	}{
		{"null", `null`, []string{"exec", file}, "expected a JSON object"},
		{"array", `[]`, []string{"exec", file}, "expected a JSON object"},
		{"duplicate cluster", `{"cluster":"first","cluster":"second"}`, []string{"exec", file}, `duplicate key "cluster"`},
		{"case variant", `{"cluster":"first","Cluster":"second"}`, []string{"exec", file}, `duplicate key "Cluster"`},
		{"Unicode case variant", `{"cluster":"first","clu\u017fter":"second"}`, []string{"exec", file}, `duplicate key "cluſter"`},
		{"distinct Unicode key", `{"wait":0,"wa\u0131t":1}`, []string{"exec", file}, `unknown field "waıt"`},
		{"empty exec filename", "", []string{"exec", "--input-file="}, emptyPath},
		{"empty portforward filename", "", []string{"portforward", "--input-file="}, emptyPath},
		{"empty remoteportforward filename", "", []string{"remoteportforward", "--input-file="}, emptyPath},
		{"empty filename before subcommand", "", []string{"--input-file=", "exec"}, emptyPath},
		{"empty before valid filename", `{}`, []string{"exec", "--input-file=", file}, emptyPath},
		{"empty after valid filename", `{}`, []string{"exec", file, "--input-file", ""}, emptyPath},
		{"partial exec", `{"cluster":"demo"}`, []string{"exec", file}, preflight},
		{"automatic local port", `{"TARGET_PORT_NUMBER":"80","local_port_number":""}`, []string{"portforward", file}, preflight},
		{"explicit empty local port overrides file", `{"remote_port_number":"443","local_port_number":"invalid"}`,
			[]string{"remoteportforward", file, "--host=example.test", "--local-port="}, preflight},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.json != "" {
				if err := os.WriteFile(filepath.Join(dir, "input.json"), []byte(tt.json), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			command := exec.CommandContext(t.Context(), binary, tt.args...)
			command.Dir = dir
			command.Env = []string{"PATH=" + dir} // Stop valid inputs at the plugin check, before AWS configuration.
			output, err := command.CombinedOutput()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 || !strings.Contains(string(output), tt.want) {
				t.Fatalf("tnnl %v returned %v and %q, want exit 1 with %q", tt.args, err, output, tt.want)
			}
		})
	}
}
