package input

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

// fgetattrlist(2) returns the buffer size, an attrreference_t, then a
// kauth_filesec (sys/kauth.h). Only the kernel interprets the ACEs.
type darwinTemplateACL struct {
	size      uint32
	reference struct {
		offset int32
		length uint32
	}
	filesec struct {
		magic        uint32
		owner, group [16]byte
		count, flags uint32
		aces         [128][24]byte // KAUTH_ACL_MAX_ENTRIES
	}
}

func (o *templateOriginal) checkAccess(staged int, stat *unix.Stat_t) error {
	const protected = unix.UF_APPEND | unix.UF_IMMUTABLE | unix.UF_DATAVAULT |
		unix.SF_APPEND | unix.SF_IMMUTABLE | unix.SF_RESTRICTED | unix.SF_NOUNLINK
	if o.stat.Flags&protected != stat.Flags&protected {
		return fmt.Errorf("additional file protection flags differ: %w", errors.ErrUnsupported)
	}
	_, matches, err := compareDarwinTemplateACLs(int(o.Fd()), staged)
	if err == nil && !matches {
		return fmt.Errorf("extended access ACL differs: %w", errors.ErrUnsupported)
	}
	return err
}

func copyTemplateACL(source, staged int) error {
	original, matches, err := compareDarwinTemplateACLs(source, staged)
	if err != nil || matches {
		return err
	}
	if original.reference.length == 0 {
		// fsetattrlist requires KAUTH_FILESEC_NOACL to remove an inherited ACL.
		original.reference.length = uint32(unsafe.Offsetof(original.filesec.aces))
		original.filesec.magic = 0x012cc16d // KAUTH_FILESEC_MAGIC
		original.filesec.count = ^uint32(0)
	}
	attrs := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Commonattr: unix.ATTR_CMN_EXTENDED_SECURITY}
	_, _, errno := unix.Syscall6(unix.SYS_FSETATTRLIST, uintptr(staged), uintptr(unsafe.Pointer(&attrs)),
		uintptr(unsafe.Pointer(&original.reference)), unsafe.Sizeof(original.reference)+uintptr(original.reference.length), 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

func compareDarwinTemplateACLs(source, staged int) (darwinTemplateACL, bool, error) {
	attrs := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Commonattr: unix.ATTR_CMN_EXTENDED_SECURITY}
	var original darwinTemplateACL
	if err := original.read(source, &attrs); err != nil {
		return original, false, err
	}
	var next darwinTemplateACL
	if err := next.read(staged, &attrs); err != nil {
		return original, false, err
	}
	return original, original == next, nil
}

func (a *darwinTemplateACL) read(fd int, attrs *unix.Attrlist) error {
	_, _, errno := unix.Syscall6(unix.SYS_FGETATTRLIST, uintptr(fd), uintptr(unsafe.Pointer(attrs)),
		uintptr(unsafe.Pointer(a)), unsafe.Sizeof(*a), unix.FSOPT_REPORT_FULLSIZE, 0)
	if errno != 0 {
		return errno
	}
	if a.reference.offset != int32(unsafe.Sizeof(a.reference)) ||
		uintptr(a.reference.length) > unsafe.Sizeof(a.filesec) ||
		uintptr(a.size) != unsafe.Offsetof(a.filesec)+uintptr(a.reference.length) {
		return fmt.Errorf("Darwin extended security attribute format: %w", errors.ErrUnsupported)
	}
	return nil
}
