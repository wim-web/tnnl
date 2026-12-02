package update

import "golang.org/x/sys/unix"

const targetIdentityFlags = unix.O_PATH | unix.O_NOFOLLOW
