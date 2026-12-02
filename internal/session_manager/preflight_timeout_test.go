package session_manager

import (
	"context"
	"os"
	"testing"
)

func TestPreflightAllowsSlowVersionResponse(t *testing.T) {
	fixture := installPreflightHelper(t, helperModeSlowVersion)

	if _, err := Preflight(context.Background()); err != nil {
		t.Fatalf("Preflight() rejected a plugin responding after 1.5s: %v", err)
	}
	// The helper records its invocation after the response delay.
	if _, err := os.Stat(fixture.arguments); err != nil {
		t.Fatalf("Preflight() returned without the slow plugin's invocation record: %v", err)
	}
}
