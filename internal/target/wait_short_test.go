package target

import (
	"context"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
)

func TestWaitForEligibleTasksShortWait(t *testing.T) {
	const taskARN = "arn:aws:ecs:us-east-1:123456789012:task/test/ready"
	for _, tc := range []struct {
		name                string
		maxWait             time.Duration
		firstLookupDuration time.Duration
	}{
		{name: "one second", maxWait: time.Second},
		{name: "two seconds", maxWait: 2 * time.Second},
		{name: "slow first lookup", maxWait: time.Second, firstLookupDuration: 600 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Unix(0, 0)
			clock := &fakeWaitClock{now: start}
			readyAt := start.Add(tc.firstLookupDuration + 200*time.Millisecond)
			client := &waitECS{
				listTasks: func(_ context.Context, _ *ecs.ListTasksInput, call int) (*ecs.ListTasksOutput, error) {
					if call == 0 {
						clock.now = clock.now.Add(tc.firstLookupDuration)
					}
					if clock.Now().Before(readyAt) {
						return &ecs.ListTasksOutput{}, nil
					}
					return &ecs.ListTasksOutput{TaskArns: []string{taskARN}}, nil
				},
			}

			tasks, err := NewResolver(client).WaitForEligibleTasks(t.Context(), "test", "", tc.maxWait, clock)
			if err != nil {
				t.Fatalf("WaitForEligibleTasks() made %d lookup(s) in %v and returned %v", len(client.listContexts), clock.Now().Sub(start), err)
			}
			if len(tasks) != 1 || aws.ToString(tasks[0].TaskArn) != taskARN {
				t.Fatalf("WaitForEligibleTasks() returned %v, want task %q", tasks, taskARN)
			}
			if elapsed := clock.Now().Sub(start); elapsed >= tc.maxWait {
				t.Fatalf("task returned after %v, want before %v", elapsed, tc.maxWait)
			}
		})
	}
}
