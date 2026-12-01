//go:build !unix

package session_manager

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
)

func NotifyContext(parent context.Context) (context.Context, context.CancelFunc) {
	return signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
}

func preparePluginProcess(context.Context, *exec.Cmd, *os.File) (func() error, error) {
	return func() error { return nil }, nil
}
