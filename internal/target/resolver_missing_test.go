package target

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/ecs/types"
)

func TestWaitForEligibleTasksDescribeMissing(t *testing.T) {
	const ready = "arn:aws:ecs:us-east-1:123456789012:task/test/ready"
	const gone = "arn:aws:ecs:us-east-1:123456789012:task/test/gone"
	denied := &types.AccessDeniedException{Message: aws.String("access denied to DescribeTasks")}

	tests := []struct {
		name        string
		listings    [][]string
		describeErr error
		wantARNs    []string
	}{
		{name: "ready alongside missing", listings: [][]string{{gone, ready}}, wantARNs: []string{ready}},
		{name: "all missing then ready", listings: [][]string{{gone}, {ready}}, wantARNs: []string{ready}},
		{name: "access denied", listings: [][]string{{ready}}, describeErr: denied},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &waitECS{
				listTasks: func(_ context.Context, _ *ecs.ListTasksInput, poll int) (*ecs.ListTasksOutput, error) {
					if poll >= len(tt.listings) {
						t.Fatalf("unexpected ListTasks poll %d", poll+1)
					}
					return &ecs.ListTasksOutput{TaskArns: tt.listings[poll]}, nil
				},
				describeTasks: func(_ context.Context, input *ecs.DescribeTasksInput, _ int) (*ecs.DescribeTasksOutput, error) {
					if tt.describeErr != nil {
						return nil, tt.describeErr
					}
					out := &ecs.DescribeTasksOutput{}
					for _, arn := range input.Tasks {
						switch arn {
						case gone:
							out.Failures = append(out.Failures, types.Failure{Arn: aws.String(gone), Reason: aws.String("MISSING")})
						case ready:
							out.Tasks = append(out.Tasks, waitReadyTask(ready))
						}
					}
					return out, nil
				},
			}
			clock := &fakeWaitClock{}
			tasks, err := NewResolver(client).WaitForEligibleTasks(t.Context(), "test", "", 5*time.Second, clock)
			if !errors.Is(err, tt.describeErr) {
				t.Errorf("WaitForEligibleTasks() error = %v, want %v", err, tt.describeErr)
			}
			if got := resolverTaskARNs(tasks); !slices.Equal(got, tt.wantARNs) {
				t.Errorf("WaitForEligibleTasks() ARNs = %v, want %v", got, tt.wantARNs)
			}
			if got, want := len(clock.sleeps), len(tt.listings)-1; got != want {
				t.Errorf("Sleep calls = %d, want %d", got, want)
			}
		})
	}
}

func TestResolverEligibleTasksRejectsMissingFromAnotherBatch(t *testing.T) {
	arns := make([]string, describeTasksLimit+1)
	for i := range arns {
		arns[i] = fmt.Sprintf("task-%d", i)
	}
	nextBatchARN := arns[describeTasksLimit]
	client := &fakeECS{
		taskPages: map[string]*ecs.ListTasksOutput{"": {TaskArns: arns}},
		describe: func(context.Context, *ecs.DescribeTasksInput) (*ecs.DescribeTasksOutput, error) {
			return &ecs.DescribeTasksOutput{Failures: []types.Failure{{
				Arn: aws.String(nextBatchARN), Reason: aws.String("MISSING"),
			}}}, nil
		},
	}

	_, err := NewResolver(client).EligibleTasks(t.Context(), "test", "")
	if err == nil || !strings.Contains(err.Error(), "describe ECS task "+nextBatchARN+": MISSING") {
		t.Fatalf("EligibleTasks() error = %v, want MISSING for %s", err, nextBatchARN)
	}
}
