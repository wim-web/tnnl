package input

import "golang.org/x/sys/unix"

const posixAccessACL = "system.posix_acl_access"

func copyTemplateACL(source, staged int) error {
	acl, err := readTemplateXattr(source, posixAccessACL)
	switch err {
	case unix.ENODATA, unix.EOPNOTSUPP:
		// The staged file may have inherited the directory's default ACL.
		err := unix.Fremovexattr(staged, posixAccessACL)
		if err == unix.ENODATA || err == unix.EOPNOTSUPP {
			return nil
		}
		return err
	case nil:
		if len(acl) == 0 {
			return unix.EINVAL
		}
		return unix.Fsetxattr(staged, posixAccessACL, acl, 0)
	default:
		return err
	}
}
