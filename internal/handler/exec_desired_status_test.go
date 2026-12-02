package handler

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/wim-web/tnnl/internal/listview"
)

func TestExecHandlerAutoSelectsRunningReplacement(t *testing.T) {
	ecsClient := newHandlerECS(nil)
	ecsClient.resolveOutput.Tasks[0].DesiredStatus = aws.String("STOPPED")
	ecsClient.resolveOutput.Tasks[1].DesiredStatus = aws.String("RUNNING")

	deps := handlerDependencies(t, nil, ecsClient, &handlerSSM{}, &handlerPlugin{})
	deps.choose = func(_ context.Context, title string, options []listview.Option) (string, bool, error) {
		t.Fatalf("%s offered %d choices, want automatic selection of the running replacement", title, len(options))
		return "", false, nil
	}

	if err := execHandler(t.Context(), validExecHandlerInput(), deps); err != nil {
		t.Fatal(err)
	}
	if ecsClient.executeInput == nil {
		t.Fatal("expected ExecuteCommand on the running replacement")
	}
	if got := aws.ToString(ecsClient.executeInput.Task); got != handlerSecondTaskARN {
		t.Fatalf("ExecuteCommand task = %q, want %q", got, handlerSecondTaskARN)
	}
}
