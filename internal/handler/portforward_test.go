package handler

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/wim-web/tnnl/internal/input"
	"github.com/wim-web/tnnl/internal/listview"
	"github.com/wim-web/tnnl/internal/session_manager"
)

func TestPortForwardHandlerPreflightFailureStopsBeforeAWS(t *testing.T) {
	preflightErr := errors.New("preflight sentinel")
	var events []string
	deps := dependencies{
		preflight: func(context.Context) (session_manager.Plugin, error) {
			appendEvent(&events, "preflight")
			return nil, preflightErr
		},
		loadConfig: func(context.Context) (aws.Config, error) {
			t.Fatal("loadConfig called after preflight failure")
			return aws.Config{}, nil
		},
		newECS: func(aws.Config) ecsAPI { t.Fatal("newECS called"); return nil },
		newSSM: func(aws.Config) ssmAPI { t.Fatal("newSSM called"); return nil },
		choose: func(context.Context, string, []listview.Option) (string, bool, error) {
			t.Fatal("chooser called")
			return "", false, nil
		},
	}

	err := portForwardHandler(context.Background(), validPortHandlerInput(""), deps)
	if !errors.Is(err, preflightErr) {
		t.Fatalf("portForwardHandler() error = %v, want errors.Is(preflightErr)", err)
	}
	if !reflect.DeepEqual(events, []string{"preflight"}) {
		t.Fatalf("events = %#v, want preflight only", events)
	}
}

func TestPortForwardHandlerSelectsSecondReplica(t *testing.T) {
	ctx := context.WithValue(context.Background(), handlerContextKey{}, "port-context")
	var events []string
	ecsClient := newHandlerECS(&events)
	ssmClient := &handlerSSM{events: &events, startOutput: validHandlerStartOutput()}
	plugin := &handlerPlugin{events: &events}
	deps := handlerDependencies(t, &events, ecsClient, ssmClient, plugin)

	err := portForwardHandler(ctx, validPortHandlerInput(""), deps)
	if err != nil {
		t.Fatalf("portForwardHandler() error = %v", err)
	}
	wantEvents := []string{
		"preflight", "load-config", "list-tasks", "describe-targets", "choose-task",
		"start-session", "plugin-run",
	}
	if !reflect.DeepEqual(events, wantEvents) {
		t.Fatalf("events = %#v, want %#v", events, wantEvents)
	}
	if ssmClient.startCalls != 1 || ssmClient.startCtx != ctx {
		t.Fatalf("StartSession calls/context = %d/%v, want 1/original %v", ssmClient.startCalls, ssmClient.startCtx, ctx)
	}
	wantTarget := "ecs:production_task-second_runtime-second"
	if got := aws.ToString(ssmClient.startInput.Target); got != wantTarget {
		t.Fatalf("StartSession target = %q, want second replica %q", got, wantTarget)
	}
	if plugin.invocation.Target != wantTarget || plugin.invocation.Region != handlerRegion {
		t.Fatalf("plugin invocation = %#v", plugin.invocation)
	}
}

func TestPortForwardHandlerPluginFailureTerminatesAfterPlugin(t *testing.T) {
	pluginErr := errors.New("plugin sentinel")
	var events []string
	ecsClient := newHandlerECS(&events)
	ssmClient := &handlerSSM{events: &events, startOutput: validHandlerStartOutput()}
	plugin := &handlerPlugin{events: &events, run: func(context.Context, session_manager.Invocation) error {
		return pluginErr
	}}
	deps := handlerDependencies(t, &events, ecsClient, ssmClient, plugin)

	err := portForwardHandler(context.Background(), validPortHandlerInput(""), deps)
	if !errors.Is(err, pluginErr) {
		t.Fatalf("error = %v, want errors.Is(pluginErr)", err)
	}
	if ssmClient.terminateCalls != 1 || aws.ToString(ssmClient.terminateInput.SessionId) != handlerSessionID {
		t.Fatalf("TerminateSession calls/input = %d/%#v", ssmClient.terminateCalls, ssmClient.terminateInput)
	}
	if !reflect.DeepEqual(events[len(events)-2:], []string{"plugin-run", "terminate-session"}) {
		t.Fatalf("last events = %#v", events)
	}
}

func TestPortForwardHandlerViewCancellationDoesNotStartSession(t *testing.T) {
	var events []string
	ecsClient := newHandlerECS(&events)
	ssmClient := &handlerSSM{events: &events, startOutput: validHandlerStartOutput()}
	plugin := &handlerPlugin{events: &events}
	deps := handlerDependencies(t, &events, ecsClient, ssmClient, plugin)
	deps.choose = func(context.Context, string, []listview.Option) (string, bool, error) {
		appendEvent(&events, "choose-task")
		return "", true, nil
	}

	if err := portForwardHandler(context.Background(), validPortHandlerInput(""), deps); err != nil {
		t.Fatalf("error = %v, want nil", err)
	}
	if ssmClient.startCalls != 0 || plugin.calls != 0 {
		t.Fatalf("calls after cancellation: start=%d plugin=%d", ssmClient.startCalls, plugin.calls)
	}
}

func validPortHandlerInput(localPort string) input.PortForwardInput {
	return input.PortForwardInput{
		EcsParameter:     input.EcsParameter{Cluster: handlerClusterARN, Service: "service-web"},
		TargetPortNumber: "5432",
		LocalPortNumber:  localPort,
	}
}

func validHandlerStartOutput() *ssm.StartSessionOutput {
	return &ssm.StartSessionOutput{
		SessionId:  aws.String(handlerSessionID),
		StreamUrl:  aws.String("wss://handler.example"),
		TokenValue: aws.String("handler-token"),
	}
}
