//go:build darwin || linux

package input

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

type templateOriginal struct {
	*os.File
	stat unix.Stat_t
}

func openTemplateOriginal(path string, observed os.FileInfo) (*templateOriginal, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	original := &templateOriginal{File: f}
	if err := unix.Fstat(int(f.Fd()), &original.stat); err != nil {
		f.Close()
		return nil, err
	}
	before := observed.Sys().(*syscall.Stat_t)
	if before.Dev != original.stat.Dev || before.Ino != original.stat.Ino || original.stat.Mode&unix.S_IFMT != unix.S_IFREG {
		f.Close()
		return nil, errors.New("destination changed before opening")
	}
	return original, nil
}

func (o *templateOriginal) copyAccess(staged *os.File) error {
	var stat unix.Stat_t
	fd := int(staged.Fd())
	if err := unix.Fstat(fd, &stat); err != nil {
		return err
	}
	if stat.Uid != o.stat.Uid || stat.Gid != o.stat.Gid {
		if err := staged.Chown(int(o.stat.Uid), int(o.stat.Gid)); err != nil {
			return err
		}
	}
	return copyTemplateACL(int(o.Fd()), fd)
}

func (o *templateOriginal) finishMode(staged *os.File) error {
	// Both chown and writing data can clear set-ID bits.
	fd := int(staged.Fd())
	if err := unix.Fchmod(fd, uint32(o.stat.Mode&0o7777)); err != nil {
		return err
	}
	var got unix.Stat_t
	if err := unix.Fstat(fd, &got); err != nil {
		return err
	}
	// fchmod can succeed even when the filesystem silently cleared setgid.
	if got.Mode != o.stat.Mode || got.Uid != o.stat.Uid || got.Gid != o.stat.Gid {
		return fmt.Errorf("cannot reproduce original ownership or mode: %w", errors.ErrUnsupported)
	}
	return o.checkAccess(fd, &got)
}

func (o *templateOriginal) checkPath(path string) error {
	var current unix.Stat_t
	if err := unix.Lstat(path, &current); err != nil {
		return err
	}
	if current.Dev != o.stat.Dev || current.Ino != o.stat.Ino || current.Ctim != o.stat.Ctim {
		return errors.New("destination changed during replacement")
	}
	return nil
}
