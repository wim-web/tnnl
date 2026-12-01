//go:build darwin || linux

package update

import (
	"context"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func lockUpdateTarget(ctx context.Context, file *os.File) (func(), error) {
	fd := int(file.Fd())
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		switch err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err {
		case nil:
			return func() { _ = unix.Flock(fd, unix.LOCK_UN) }, nil
		case unix.EINTR:
			continue
		case unix.EWOULDBLOCK:
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(25 * time.Millisecond):
			}
		default:
			return nil, err
		}
	}
}
