package view

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/wim-web/tnnl/internal/listview"
)

func TestResolveTargetPropagatesCallerCancellationToEachChooser(t *testing.T) {
	tasks := []types.Task{
		viewReadyTask(viewFirstARN, "service:web", viewReadyContainer("web", "first"), viewReadyContainer("worker", "worker")),
		viewReadyTask(viewSecondARN, "service:web", viewReadyContainer("web", "second")),
	}
	for _, prompt := range []string{clusterChoiceTitle, taskChoiceTitle, containerChoiceTitle} {
		t.Run(prompt, func(t *testing.T) {
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			cause := errors.New("caller canceled selection")
			choose := func(promptCtx context.Context, title string, options []listview.Option) (string, bool, error) {
				if title == prompt {
					cancel(cause)
					return "", false, context.Cause(promptCtx)
				}
				return options[0].Value, false, nil
			}

			resolver := &fakeTargetResolver{clusters: []string{viewClusterARN}, tasks: tasks}
			_, quit, err := ResolveTarget(ctx, resolver, choose, "", "", 0)
			if quit || !errors.Is(err, cause) {
				t.Fatalf("ResolveTarget() quit = %t, error = %v, want caller's cancellation cause", quit, err)
			}
		})
	}
}
