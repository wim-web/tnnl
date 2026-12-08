//go:build !darwin && !linux

package update

import (
	"context"
	"fmt"
	"os"
	"runtime"
)

const targetIdentityFlags = os.O_RDONLY

var errUnsupported = fmt.Errorf(
	"tnnl update is not supported on %s: self-update is available on macOS and Linux only. "+
		"Download the latest release from %s and replace the executable manually",
	runtime.GOOS, latestReleaseURL,
)

func checkUpdateSupported() error {
	return errUnsupported
}

func lockUpdateTarget(context.Context, string) (*os.File, error) {
	return nil, errUnsupported
}

func preserveOwner(*os.File, os.FileInfo) error {
	return errUnsupported
}
