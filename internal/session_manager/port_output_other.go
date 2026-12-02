//go:build !unix

package session_manager

import (
	"io"
	"os"
)

// These platforms already report pipe errors through the original writer.
func dupPortOutput(io.Writer) (*os.File, error) { return nil, nil }
