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

// NotifyContext handles CLI interrupts until a foreground plugin owns the terminal.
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
				if sessions.Load() == 0 {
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
	foreground, _ := unix.IoctlGetInt(int(fd), unix.TIOCGPGRP)
	group, err := unix.Getpgid(0)
	if foreground > 0 && (err != nil || foreground != group) {
		// A background job must not change the foreground job's terminal.
		return closeTTY, nil
	}
	saved, err := term.GetState(fd)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("save plugin terminal settings: %w", err), closeTTY())
	}
	// The terminal sends SIGINT to the whole foreground job. An opened /dev/tty
	// identifies the controlling terminal even when the group ioctl is unavailable.
	sessions, _ := ctx.Value(terminalSessionsKey{}).(*atomic.Int32)
	pluginOwnsInterrupt := sessions != nil && (foreground > 0 || tty != stdin)
	if pluginOwnsInterrupt {
		sessions.Add(1)
	}
	return func() error {
		defer closeTTY()
		if pluginOwnsInterrupt {
			defer sessions.Add(-1)
		}
		if cmd.Process == nil {
			return nil
		}
		if current, err := term.GetState(fd); err == nil && *current == *saved {
			return nil
		}
		if err := term.Restore(fd, saved); err != nil {
			return fmt.Errorf("restore plugin terminal settings: %w", err)
		}
		return nil
	}, nil
}
