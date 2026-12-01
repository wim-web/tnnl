package update

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestVerifyCandidateVersionTimesOutWithoutCallerDeadline(t *testing.T) {
	candidatePath := writeCandidateFixture(t, "exec sleep 30")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	result := make(chan error, 1)
	started := time.Now()
	go func() {
		result <- verifyCandidateVersion(ctx, candidatePath, "v1.2.3")
	}()

	select {
	case err := <-result:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("verifyCandidateVersion() error = %v, want context.DeadlineExceeded", err)
		}
		if elapsed := time.Since(started); elapsed < 5*time.Second {
			t.Fatalf("candidate timed out after %v, want at least 5s", elapsed)
		}
	case <-time.After(10 * time.Second):
		cancel()
		err := receiveCandidateVerification(t, result, candidateHelperResultLimit)
		t.Fatalf("candidate verification reached the 10s watchdog (after caller cancellation: %v)", err)
	}
}
