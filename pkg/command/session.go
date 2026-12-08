package command

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/wim-web/tnnl/internal/session_manager"
)

type terminateFunc func(context.Context, string) error

// RemoteSession carries the plugin arguments and cleanup for a remote session.
type RemoteSession struct {
	// ID is a snapshot of the session ID returned by AWS.
	ID string
	// Invocation supplies the plugin arguments. Run uses the original AWS
	// session ID even if a caller edits ID or Invocation.Response.SessionID.
	Invocation session_manager.Invocation

	issuedID       string
	terminate      terminateFunc
	cleanupTimeout time.Duration
}

func newRemoteSession(invocation session_manager.Invocation, terminate terminateFunc) RemoteSession {
	id := invocation.Response.SessionID
	return RemoteSession{
		ID:             id,
		Invocation:     invocation,
		issuedID:       id,
		terminate:      terminate,
		cleanupTimeout: remoteSessionCleanupTimeout,
	}
}

func (s RemoteSession) Run(ctx context.Context, plugin session_manager.Plugin) error {
	invocation := s.Invocation
	if s.issuedID != "" {
		invocation.Response.SessionID = s.issuedID
	}
	if err := plugin.Run(ctx, invocation); err != nil {
		pluginErr := fmt.Errorf("session-manager-plugin handoff failed: %w", err)
		return cleanupCreatedSession(ctx, s.issuedID, s.cleanupTimeout, s.terminate, pluginErr)
	}
	return nil
}

func cleanupCreatedSession(
	ctx context.Context,
	sessionID string,
	timeout time.Duration,
	terminate terminateFunc,
	primary error,
) error {
	if sessionID == "" {
		return primary
	}

	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()

	if cleanupErr := terminate(cleanupCtx, sessionID); cleanupErr != nil {
		return errors.Join(
			primary,
			fmt.Errorf("terminate remote session %s: %w", sessionID, cleanupErr),
		)
	}
	return primary
}
