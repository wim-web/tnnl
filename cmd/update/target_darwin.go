package update

import "golang.org/x/sys/unix"

// O_EXEC from <sys/fcntl.h> pins an executable without requiring read access.
// x/sys/unix does not expose it on Darwin.
const targetIdentityFlags = 0x40000000 | unix.O_NOFOLLOW
