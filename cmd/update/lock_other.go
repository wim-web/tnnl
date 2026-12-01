//go:build !darwin && !linux

package update

import (
	"context"
	"errors"
	"os"
)

const targetIdentityFlags = os.O_RDONLY

var errUnsupported = errors.New("self-update is supported on Darwin and Linux")

func lockUpdateTarget(context.Context, string) (*os.File, error) {
	return nil, errUnsupported
}

func preserveOwner(*os.File, os.FileInfo) error {
	return errUnsupported
}
