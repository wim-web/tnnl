package session_manager

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	portStartupTimeout     = time.Minute
	sessionCreationTimeout = "Unable to establish session connection: Session creation timed out."
)

func runPortForward(cmd *exec.Cmd, cancel context.CancelFunc, sessionID, localPort string, limit time.Duration) error {
	stdout := cmd.Stdout
	dup, err := dupPortOutput(stdout)
	if err != nil {
		return fmt.Errorf("duplicate port-forward stdout: %w", err)
	}
	if dup != nil {
		defer dup.Close()
		stdout = dup
	}
	timer := time.AfterFunc(limit, cancel)
	suffix := " opened for sessionId " + sessionID + "."
	output := portForwardOutput{
		stdout:     stdout,
		cancel:     cancel,
		localPort:  strings.TrimLeft(localPort, "0"),
		openSuffix: suffix,
		expiry:     "Session: " + sessionID + " timed out.",
		timer:      timer,
		// Allow for CRLF and one extra byte to distinguish an overlong line.
		line: make([]byte, 0, max(len("Port 65535")+len(suffix), len(sessionCreationTimeout))+2),
	}
	cmd.Stdout = &output
	if cmd.WaitDelay == 0 {
		cmd.WaitDelay = pluginWaitDelay
	}
	err = cmd.Run()
	if output.writeErr != nil {
		// Wait can mask the forwarding error with the canceled plugin's exit status.
		err = fmt.Errorf("forward plugin stdout: %w", output.writeErr)
	}
	output.endLine()
	if !output.opened && !timer.Stop() {
		return errors.Join(fmt.Errorf("waiting for port listener for session %s: %w", sessionID, context.DeadlineExceeded), err)
	}
	if output.expired {
		return errors.Join(fmt.Errorf("port forwarding session %s expired: %w", sessionID, context.DeadlineExceeded), err)
	}
	if err == nil && !output.opened {
		return fmt.Errorf("plugin exited before confirming the port listener for session %s", sessionID)
	}
	return err
}

// Both port handlers in plugin 1.2.889.0 print the bound TCP port after
// Listen succeeds. Forwarded application bytes travel on the socket.
type portForwardOutput struct {
	stdout     io.Writer
	cancel     context.CancelFunc
	writeErr   error
	localPort  string
	openSuffix string
	expiry     string
	timer      *time.Timer
	line       []byte
	opened     bool
	expired    bool
}

func (o *portForwardOutput) Write(p []byte) (int, error) {
	for _, b := range p {
		if b == '\n' {
			o.endLine()
			o.line = o.line[:0]
		} else if len(o.line) < cap(o.line) {
			o.line = append(o.line, b)
		}
	}
	n, err := o.stdout.Write(p)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	if err != nil {
		o.writeErr = err
		o.cancel()
	}
	return n, err
}

func (o *portForwardOutput) endLine() {
	if len(o.line) == cap(o.line) {
		return
	}
	line := strings.TrimSuffix(string(o.line), "\r")
	if line == o.expiry || line == sessionCreationTimeout {
		o.expired = true
		return
	}
	if o.opened {
		return
	}
	rest, ok := strings.CutPrefix(line, "Port ")
	if !ok {
		return
	}
	port, ok := strings.CutSuffix(rest, o.openSuffix)
	if !ok || (o.localPort != "" && port != o.localPort) {
		return
	}
	if n, err := strconv.ParseUint(port, 10, 16); err == nil && n > 0 {
		o.opened = o.timer.Stop()
	}
}
