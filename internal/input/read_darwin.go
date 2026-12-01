package input

import (
	"unsafe"

	"golang.org/x/sys/unix"
)

func (r streamReader) wait() error {
	// Darwin poll can miss EOF when a named FIFO's last writer closes.
	nfd := max(r.fd, r.wake) + 1
	if nfd <= unix.FD_SETSIZE {
		var fds unix.FdSet
		fds.Set(r.fd)
		fds.Set(r.wake)
		_, err := unix.Select(nfd, &fds, nil, nil, nil)
		return err
	}
	// The libc select variant used by x/sys caps nfds at FD_SETSIZE.
	// Darwin's select syscall accepts a bit set sized to the actual descriptors.
	fds := make([]uint32, (nfd+31)/32)
	fds[r.fd/32] |= 1 << uint(r.fd%32)
	fds[r.wake/32] |= 1 << uint(r.wake%32)
	_, _, errno := unix.Syscall6(unix.SYS_SELECT, uintptr(nfd), uintptr(unsafe.Pointer(&fds[0])), 0, 0, 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}
