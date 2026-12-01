package target

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/ecs"
)

func TestWaitForEligibleTasksInFlightDeadline(t *testing.T) {
	const maxWait = 3 * time.Second
	for _, tc := range []struct {
		name          string
		callerTimeout time.Duration
	}{
		{"wait deadline", time.Minute},
		{"caller deadline", time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				callerCause := errors.New("caller stopped waiting")
				ctx, cancel := context.WithTimeoutCause(t.Context(), tc.callerTimeout, callerCause)
				defer cancel()
				client := &waitECS{
					listTasks: func(ctx context.Context, _ *ecs.ListTasksInput, _ int) (*ecs.ListTasksOutput, error) {
						<-ctx.Done()
						return nil, context.Cause(ctx)
					},
				}

				_, err := NewResolver(client).WaitForEligibleTasks(ctx, "example", "web", maxWait, RealClock())
				assertResolverAPIError(t, err, context.DeadlineExceeded, "list ECS tasks", "example")
				wantCallerCause := tc.callerTimeout < maxWait
				if got := errors.Is(err, callerCause); got != wantCallerCause {
					t.Errorf("errors.Is(%v, callerCause) = %t, want %t", err, got, wantCallerCause)
				}
				if strings.Contains(err.Error(), "no eligible ECS task") {
					t.Errorf("incomplete ListTasks reported task readiness: %v", err)
				}
			})
		})
	}
}

func TestWaitForEligibleTasksEmptyPollsUntilDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := &waitECS{}
		_, err := NewResolver(client).WaitForEligibleTasks(t.Context(), "example", "web", 3*time.Second, RealClock())
		assertNoEligibleTasksError(t, err, "no eligible ECS task", "example", "web", "3s", "ExecuteCommandAgent")
		if errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("completed empty polls returned a request deadline: %v", err)
		}
		if calls := len(client.listContexts); calls < 2 {
			t.Errorf("ListTasks calls = %d, want repeated empty polls", calls)
		}
	})
}
