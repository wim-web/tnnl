//go:build unix

package session_manager

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/unix"
)

type terminalSessionsKey struct{}

// NotifyContext lets an active foreground plugin handle terminal interrupts.
// SIGTERM and cancellation by the caller apply throughout the session.
func NotifyContext(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, stopTerm := signal.NotifyContext(parent, syscall.SIGTERM)
	sessions := new(atomic.Int32)
	ctx, cancel := context.WithCancelCause(context.WithValue(ctx, terminalSessionsKey{}, sessions))
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case sig := <-interrupt:
				// A terminal SIGINT reaches the plugin while our group is in the foreground.
				if sessions.Load() == 0 || !inForegroundProcessGroup() {
					cancel(fmt.Errorf("signal: %s", sig))
					return
				}
			}
		}
	}()
	return ctx, func() {
		signal.Stop(interrupt)
		stopTerm()
		cancel(nil)
	}
}

func inForegroundProcessGroup() bool {
	if term.IsTerminal(os.Stdin.Fd()) && ownsTerminal(os.Stdin) {
		return true
	}
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return false
	}
	defer tty.Close()
	return ownsTerminal(tty)
}

func ownsTerminal(tty *os.File) bool {
	foreground, err := unix.IoctlGetInt(int(tty.Fd()), unix.TIOCGPGRP)
	if err != nil {
		return foregroundOnDevTTY(tty)
	}
	group, err := unix.Getpgid(0)
	return err == nil && foreground > 0 && foreground == group
}

func preparePluginProcess(ctx context.Context, cmd *exec.Cmd, stdin *os.File) (func() error, error) {
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 2 * time.Second

	tty := stdin
	closeTTY := func() error { return nil }
	if !term.IsTerminal(tty.Fd()) {
		// Redirected streams can still belong to a foreground terminal job.
		var err error
		tty, err = os.Open("/dev/tty")
		if err != nil {
			return closeTTY, nil
		}
		closeTTY = tty.Close
	}
	fd := tty.Fd()
	var saved *term.State
	if ownsTerminal(tty) {
		var err error
		saved, err = term.GetState(fd)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("save plugin terminal settings: %w", err), closeTTY())
		}
	}
	sessions, _ := ctx.Value(terminalSessionsKey{}).(*atomic.Int32)
	if sessions != nil {
		sessions.Add(1)
	}
	return func() error {
		defer closeTTY()
		if sessions != nil {
			defer sessions.Add(-1)
		}
		if saved == nil || cmd.Process == nil {
			return nil
		}
		if current, err := term.GetState(fd); err == nil && *current == *saved {
			return nil
		}
		if !ownsTerminal(tty) {
			return nil
		}
		if err := term.Restore(fd, saved); err != nil {
			return fmt.Errorf("restore plugin terminal settings: %w", err)
		}
		return nil
	}, nil
}
