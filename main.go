package main

import (
	"context"
	"fmt"
	"os"

	"github.com/wim-web/tnnl/cmd"
	_ "github.com/wim-web/tnnl/cmd/exec"
	_ "github.com/wim-web/tnnl/cmd/portforward"
	_ "github.com/wim-web/tnnl/cmd/remoteportforward"
	_ "github.com/wim-web/tnnl/cmd/update"
	"github.com/wim-web/tnnl/internal/session_manager"
)

func main() {
	ctx, stop := session_manager.NotifyContext(context.Background())
	defer stop()

	if err := cmd.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
