package input

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"golang.org/x/sys/unix"
)

// Labels and ACL formats other than the POSIX access ACL may be supplied
// by the filesystem. A staged file may already have the same security label.
func (o *templateOriginal) checkAccess(staged int, _ *unix.Stat_t) error {
	old, err := templateSecurityXattrs(int(o.Fd()))
	if err != nil {
		return err
	}
	next, err := templateSecurityXattrs(staged)
	if err != nil {
		return err
	}
	if !maps.Equal(old, next) {
		return fmt.Errorf("security attributes differ: %w", errors.ErrUnsupported)
	}
	return nil
}

func templateSecurityXattrs(fd int) (map[string]string, error) {
	size, err := unix.Flistxattr(fd, nil)
	if err == unix.ENOTSUP {
		return nil, nil
	}
	if err != nil || size == 0 {
		return nil, err
	}
	names := make([]byte, size)
	n, err := unix.Flistxattr(fd, names)
	if err != nil {
		return nil, err
	}
	values := make(map[string]string)
	for name := range strings.SplitSeq(string(names[:n]), "\x00") {
		if !strings.HasPrefix(name, "system.") && !strings.HasPrefix(name, "security.") && !strings.HasPrefix(name, "trusted.") {
			continue
		}
		value, err := readTemplateXattr(fd, name)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		values[name] = string(value)
	}
	return values, nil
}

func readTemplateXattr(fd int, name string) ([]byte, error) {
	size, err := unix.Fgetxattr(fd, name, nil)
	if err != nil || size == 0 {
		return nil, err
	}
	value := make([]byte, size)
	n, err := unix.Fgetxattr(fd, name, value)
	if err != nil {
		return nil, err
	}
	return value[:n], nil
}
