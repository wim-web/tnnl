//go:build unix

package session_manager

import (
	"io"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// Go raises SIGPIPE on a broken pipe written through fd 1 or 2. Use a
// session-owned descriptor so the forwarding error can reach session cleanup.
func dupPortOutput(stdout io.Writer) (*os.File, error) {
	f, ok := stdout.(*os.File)
	if !ok {
		return nil, nil
	}
	conn, err := f.SyscallConn()
	if err != nil {
		return nil, err
	}
	var fd int
	var dupErr error
	if err := conn.Control(func(src uintptr) {
		// F_DUPFD also works on AIX, where Go lacks F_DUPFD_CLOEXEC.
		syscall.ForkLock.RLock()
		defer syscall.ForkLock.RUnlock()
		fd, dupErr = unix.FcntlInt(src, unix.F_DUPFD, 3)
		if dupErr == nil {
			unix.CloseOnExec(fd)
		}
	}); err != nil {
		return nil, err
	}
	if dupErr != nil {
		return nil, dupErr
	}
	return os.NewFile(uintptr(fd), f.Name()), nil
}
