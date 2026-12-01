package handler

import (
	"context"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/wim-web/tnnl/internal/input"
	"github.com/wim-web/tnnl/internal/target"
	"github.com/wim-web/tnnl/internal/view"
	"github.com/wim-web/tnnl/pkg/command"
)

func PortforwardHandler(ctx context.Context, in input.PortForwardInput) error {
	return portForwardHandler(ctx, in, productionDependencies())
}

func portForwardHandler(ctx context.Context, in input.PortForwardInput, deps dependencies) error {
	params := portForwardParameters(in.TargetPortNumber, in.LocalPortNumber)
	return portforwardHandler(ctx, command.PORT_FORWARD_DOCUMENT_NAME, params, in.EcsParameter, deps)
}

func RemotePortforwardHandler(ctx context.Context, in input.RemotePortForwardInput) error {
	return remotePortForwardHandler(ctx, in, productionDependencies())
}

func remotePortForwardHandler(ctx context.Context, in input.RemotePortForwardInput, deps dependencies) error {
	params := portForwardParameters(in.RemotePortNumber, in.LocalPortNumber)
	params["host"] = []string{in.Host}
	return portforwardHandler(ctx, command.REMOTE_PORT_FORWARD_DOCUMENT_NAME, params, in.EcsParameter, deps)
}

func portForwardParameters(portNumber, localPortNumber string) map[string][]string {
	params := map[string][]string{"portNumber": {portNumber}}
	// Omission lets the plugin bind port 0 and report the port its listener received.
	if strings.TrimSpace(localPortNumber) != "" {
		params["localPortNumber"] = []string{localPortNumber}
	}
	return params
}

func portforwardHandler(
	ctx context.Context,
	doc command.DocumentName,
	parameters map[string][]string,
	ecsParam input.EcsParameter,
	deps dependencies,
) error {
	plugin, err := deps.preflight(ctx)
	if err != nil {
		return err
	}

	cfg, err := deps.loadConfig(ctx)
	if err != nil {
		return fmt.Errorf("load AWS configuration: %w", err)
	}

	ecsClient := deps.newECS(cfg)
	resolved, quit, err := view.ResolveTarget(
		ctx,
		target.NewResolver(ecsClient),
		deps.choose,
		ecsParam.Cluster,
		ecsParam.Service,
		0,
	)
	if err != nil {
		return err
	}
	if quit {
		return nil
	}

	ssmClient := deps.newSSM(cfg)
	remote, err := command.StartPortForwardSession(
		ctx,
		ssmClient,
		command.PortTarget{SSMTarget: resolved.SSMTarget()},
		cfg.Region,
		doc,
		parameters,
	)
	if err != nil {
		return err
	}

	remote.Invocation.SSMBaseEndpoint = aws.ToString(ssmClient.Options().BaseEndpoint)
	return remote.Run(ctx, plugin)
}
