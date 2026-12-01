package cmd

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/wim-web/tnnl/cmd/exec"
	"github.com/wim-web/tnnl/cmd/portforward"
	"github.com/wim-web/tnnl/cmd/remoteportforward"
	"github.com/wim-web/tnnl/cmd/update"
	"github.com/wim-web/tnnl/internal/buildinfo"
)

// Version is the version displayed by tnnl.
var Version = buildinfo.Current()

// RootCmd holds the legacy command tree. Call RootCmd.ExecuteContext to run this tree after customizing it.
//
// Deprecated: Use [NewRootCommand] for each invocation.
var RootCmd = newRootCommand(
	exec.ExecCmd,
	portforward.PortforwardCmd,
	remoteportforward.RemoteportforwardCmd,
	update.UpdateCmd,
)

// NewRootCommand builds the complete tnnl command tree for one invocation.
func NewRootCommand() *cobra.Command {
	return newRootCommand(
		exec.NewCommand(),
		portforward.NewCommand(),
		remoteportforward.NewCommand(),
		update.NewCommand(),
	)
}

func newRootCommand(children ...*cobra.Command) *cobra.Command {
	var shortVersion bool
	root := &cobra.Command{
		Use:   "tnnl",
		Short: "Use ECS Exec and port forwarding through AWS Systems Manager Session Manager",
		Long: "tnnl selects a ready ECS task and container for exec or port forwarding.\n" +
			"AWS credentials and Region come from the AWS SDK default configuration chain; set\n" +
			"AWS_PROFILE/AWS_REGION or run through tools such as `aws-vault exec NAME -- tnnl ...`.\n" +
			"session-manager-plugin (Session Manager Plugin) must be installed and available on PATH.",
		SilenceErrors: true,
		SilenceUsage:  true,
		// Preserve Cobra's top-level subcommand lookup and validate arguments after "--".
		PreRunE: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if shortVersion {
				return writeVersion(cmd)
			}
			return cmd.Help()
		},
	}
	root.Flags().BoolVarP(&shortVersion, "version", "v", false, "Print the version")
	root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return writeVersion(cmd)
		},
	})
	root.AddCommand(children...)
	return root
}

// ExecuteContext runs a fresh tnnl command tree with the process arguments.
func ExecuteContext(ctx context.Context) error {
	return NewRootCommand().ExecuteContext(ctx)
}

func writeVersion(cmd *cobra.Command) error {
	if _, err := fmt.Fprintln(cmd.OutOrStdout(), Version); err != nil {
		return fmt.Errorf("write version: %w", err)
	}

	return nil
}
