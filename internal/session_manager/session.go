package session_manager

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

const CommandName = "session-manager-plugin"

const sessionResponseEnv = "AWS_SSM_START_SESSION_RESPONSE"

const pluginWaitDelay = 200 * time.Millisecond

type SessionResponse struct {
	SessionID  string `json:"SessionId"`
	StreamURL  string `json:"StreamUrl"`
	TokenValue string `json:"TokenValue"`
}

type Invocation struct {
	Response SessionResponse
	Region   string
	Target   string
	// An empty base endpoint lets the plugin's SDK resolve regional, FIPS and dual-stack endpoints.
	SSMBaseEndpoint string

	// Shell sessions leave LocalPortNumber nil. An empty port or "0" lets
	// the port-forwarding plugin choose the listener port.
	LocalPortNumber *string
}

func (i Invocation) arguments() ([]string, error) {
	if strings.TrimSpace(i.Response.SessionID) == "" ||
		strings.TrimSpace(i.Response.StreamURL) == "" ||
		strings.TrimSpace(i.Response.TokenValue) == "" {
		return nil, errors.New("session response is missing id, stream URL, or token")
	}
	if strings.TrimSpace(i.Region) == "" {
		return nil, errors.New("AWS region is required for session-manager-plugin")
	}
	if strings.TrimSpace(i.Target) == "" {
		return nil, errors.New("session target is required for session-manager-plugin")
	}

	response, err := json.Marshal(i.Response)
	if err != nil {
		return nil, fmt.Errorf("encode plugin session response: %w", err)
	}
	request, err := json.Marshal(struct {
		Target string `json:"Target"`
	}{Target: i.Target})
	if err != nil {
		return nil, fmt.Errorf("encode plugin request: %w", err)
	}

	return []string{
		string(response),
		i.Region,
		"StartSession",
		"", // Let the plugin inherit the same credential chain as the parent.
		string(request),
		i.SSMBaseEndpoint,
	}, nil
}

type Plugin interface {
	Run(context.Context, Invocation) error
}

type Runner struct {
	path    string
	version pluginVersion
}

type pluginVersion [4]uint64

// The AWS CLI treats missing components as zero and unrecognized versions as legacy.
func parsePluginVersion(output string) (version pluginVersion) {
	parts := strings.SplitN(strings.Join(strings.Fields(output), ""), ".", len(version)+1)
	if len(parts) > len(version) {
		return pluginVersion{}
	}
	for i, part := range parts {
		if part == "" || strings.Trim(part, "0123456789") != "" {
			return pluginVersion{}
		}
		// A decimal component that overflows uint64 saturates above the cutoff.
		version[i], _ = strconv.ParseUint(part, 10, 64)
	}
	return version
}

func (v pluginVersion) supportsResponseEnv() bool {
	lastWithoutEnv := pluginVersion{1, 2, 497, 0}
	return slices.Compare(v[:], lastWithoutEnv[:]) > 0
}

type dependencies struct {
	lookPath       func(string) (string, error)
	versionOutput  func(context.Context, string) ([]byte, error)
	preflightLimit time.Duration
}

func Preflight(ctx context.Context) (Plugin, error) {
	return preflight(ctx, dependencies{
		lookPath:       exec.LookPath,
		versionOutput:  pluginVersionOutput,
		preflightLimit: 3 * time.Second,
	})
}

func pluginVersionOutput(ctx context.Context, path string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Env = pluginEnvironment()
	// A descendant may retain the output pipes after the plugin exits.
	cmd.WaitDelay = pluginWaitDelay
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	// Preflight also accepts plugins that print their version only on stderr.
	if len(bytes.TrimSpace(stdout)) == 0 {
		return stderr.Bytes(), err
	}
	if err != nil && stderr.Len() > 0 {
		stdout = append(stdout, '\n')
		stdout = append(stdout, stderr.Bytes()...)
	}
	return stdout, err
}

func preflight(ctx context.Context, deps dependencies) (*Runner, error) {
	path, err := deps.lookPath(CommandName)
	if err != nil {
		return nil, fmt.Errorf(
			"%s is required; install it and verify `%s --version`: %w",
			CommandName,
			CommandName,
			err,
		)
	}

	checkCtx, cancel := context.WithTimeout(ctx, deps.preflightLimit)
	defer cancel()

	output, err := deps.versionOutput(checkCtx, path)
	if err != nil {
		processErr := fmt.Errorf(
			"%s --version failed: %s: %w",
			CommandName,
			strings.TrimSpace(string(output)),
			err,
		)
		if contextErr := checkCtx.Err(); contextErr != nil {
			return nil, errors.Join(processErr, contextErr)
		}
		return nil, processErr
	}
	version := strings.TrimSpace(string(output))
	if version == "" {
		return nil, fmt.Errorf("%s --version returned empty output", CommandName)
	}

	return &Runner{path: path, version: parsePluginVersion(version)}, nil
}

func pluginEnvironment() []string {
	return slices.DeleteFunc(os.Environ(), func(entry string) bool {
		return strings.HasPrefix(entry, sessionResponseEnv+"=")
	})
}

func (r *Runner) Run(ctx context.Context, invocation Invocation) (err error) {
	arguments, err := invocation.arguments()
	if err != nil {
		return err
	}

	env := pluginEnvironment()
	if r.version.supportsResponseEnv() {
		env = append(env, sessionResponseEnv+"="+arguments[0])
		arguments[0] = sessionResponseEnv
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(runCtx, r.path, arguments...)
	cmd.Env = env
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	restore, err := preparePluginProcess(ctx, cmd, os.Stdin)
	if err != nil {
		return err
	}
	defer func() {
		if restoreErr := restore(); restoreErr != nil {
			err = errors.Join(err, restoreErr)
		}
	}()
	if invocation.LocalPortNumber != nil {
		err = runPortForward(cmd, cancel, invocation.Response.SessionID, *invocation.LocalPortNumber, portStartupTimeout)
	} else {
		err = cmd.Run()
	}
	if err != nil {
		runErr := fmt.Errorf("run %s: %w", CommandName, err)
		if contextErr := ctx.Err(); contextErr != nil {
			return errors.Join(runErr, contextErr)
		}
		return runErr
	}
	return nil
}
