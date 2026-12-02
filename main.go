package main

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/wim-web/tnnl/cmd"
	"github.com/wim-web/tnnl/internal/session_manager"
)

func main() {
	os.Exit(runCLI(cmd.NewRootCommand()))
}

func runCLI(root *cobra.Command) int {
	ctx, stop := session_manager.NotifyContext(context.Background())
	defer stop()

	if err := root.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
