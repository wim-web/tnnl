package exec

import (
	"github.com/spf13/cobra"
	"github.com/wim-web/tnnl/cmd/inputfile"
	"github.com/wim-web/tnnl/internal/input"
)

// Deprecated: Use [NewMakeInputFileCommand] for each invocation.
var MakeInputFileCmd = NewMakeInputFileCommand()

// NewMakeInputFileCommand builds the exec input template command.
func NewMakeInputFileCommand() *cobra.Command {
	return inputfile.New("exec", "exec-input.json", input.ExecInput{Cmd: "sh"})
}
