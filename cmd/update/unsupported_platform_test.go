//go:build !darwin && !linux

package update

import (
	"context"
	"errors"
	"io"
	"runtime"
	"strings"
	"testing"
)

func TestRunRejectsUnsupportedPlatformBeforeResolvingExecutable(t *testing.T) {
	resolved := false
	u := updater{
		executablePath: func() (string, error) {
			resolved = true
			return "", nil
		},
	}

	err := u.run(context.Background(), io.Discard)
	if !errors.Is(err, errUnsupported) {
		t.Fatalf("run error = %v, want errUnsupported", err)
	}
	if resolved {
		t.Error("resolved the executable before rejecting the platform")
	}
	for _, want := range []string{runtime.GOOS, "macOS and Linux", latestReleaseURL, "manually"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("platform error %q does not contain %q", err, want)
		}
	}
}
