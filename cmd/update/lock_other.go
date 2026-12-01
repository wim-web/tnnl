//go:build !darwin && !linux

package update

import (
	"context"
	"errors"
	"os"
)

func lockUpdateTarget(context.Context, *os.File) (func(), error) {
	return nil, errors.New("self-update is supported on Darwin and Linux")
}
