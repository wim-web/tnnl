package portforward

import (
	"github.com/spf13/cobra"
	"github.com/wim-web/tnnl/cmd/inputfile"
	"github.com/wim-web/tnnl/internal/input"
)

// Deprecated: Use [NewMakeInputFileCommand] for each invocation.
var MakeInputFileCmd = NewMakeInputFileCommand()

// NewMakeInputFileCommand builds the portforward input template command.
func NewMakeInputFileCommand() *cobra.Command {
	return inputfile.New("portforward", "portforward-input.json", input.PortForwardInput{})
}
