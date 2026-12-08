//go:build darwin || linux

package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func checkUpdateSupported() error {
	return nil
}

func lockUpdateTarget(ctx context.Context, target string) (*os.File, error) {
	// Keep the sidecar across renames and unlocks so waiters share one inode.
	// Linux NFS needs write access to acquire an exclusive flock.
	path := filepath.Join(filepath.Dir(target), "."+filepath.Base(target)+".update.lock")
	file, err := openUpdateLock(path, target)
	if err != nil {
		return nil, err
	}
	if err := lockSidecar(ctx, file); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func openUpdateLock(path, target string) (*os.File, error) {
	const flags = os.O_RDWR | unix.O_NOFOLLOW | unix.O_NONBLOCK
	file, err := os.OpenFile(path, flags, 0)
	if !errors.Is(err, os.ErrNotExist) {
		return file, err
	}
	info, err := os.Lstat(target)
	if err != nil {
		return nil, fmt.Errorf("stat current executable: %w", err)
	}
	if int(info.Sys().(*syscall.Stat_t).Uid) == os.Geteuid() {
		return os.OpenFile(path, flags|os.O_CREATE, 0o600)
	}

	// A privileged update must leave the installation owner able to lock the
	// next update. Publish the owned file only if no other creator won.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tnnl-lock-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if err := preserveOwner(tmp, info); err != nil {
		return nil, fmt.Errorf("set update lock ownership: %w", err)
	}
	if err := os.Link(tmp.Name(), path); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	return os.OpenFile(path, flags, 0)
}

func lockSidecar(ctx context.Context, file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("update lock %q is not a regular file", file.Name())
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		switch err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err {
		case nil:
			atPath, err := os.Lstat(file.Name())
			if err != nil {
				return err
			}
			if !os.SameFile(info, atPath) {
				return errors.New("update lock changed while waiting, retry")
			}
			return nil
		case unix.EINTR:
			continue
		case unix.EWOULDBLOCK:
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(25 * time.Millisecond):
			}
		default:
			return err
		}
	}
}

func preserveOwner(replacement *os.File, installed os.FileInfo) error {
	info, err := replacement.Stat()
	if err != nil {
		return err
	}
	have := info.Sys().(*syscall.Stat_t)
	want := installed.Sys().(*syscall.Stat_t)
	if have.Uid == want.Uid && have.Gid == want.Gid {
		return nil
	}
	return replacement.Chown(int(want.Uid), int(want.Gid))
}
