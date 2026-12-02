//go:build darwin || linux

package update

import (
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func TestUpdateReusesWritableLockFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), binaryName)
	writeInstalledVersion(t, path, "1.0.0")
	acquire := func() os.FileInfo {
		lock, err := lockUpdateTarget(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		flags, err := unix.FcntlInt(lock.Fd(), unix.F_GETFL, 0)
		if err != nil {
			t.Fatal(err)
		}
		if flags&unix.O_ACCMODE == unix.O_RDONLY {
			t.Error("read-only lock descriptor cannot take an exclusive flock on Linux NFS")
		}
		info, err := lock.Stat()
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	first := acquire()
	if !os.SameFile(first, acquire()) {
		t.Error("lock file replaced between acquisitions")
	}
}

func TestUpdatePreservesInstalledOwnership(t *testing.T) {
	path := filepath.Join(t.TempDir(), binaryName)
	writeInstalledVersion(t, path, "1.0.0")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	owner := before.Sys().(*syscall.Stat_t)
	uid, gid := int(owner.Uid), int(owner.Gid)
	if os.Geteuid() == 0 {
		uid = 1
		gid = 1
	} else {
		groups, err := os.Getgroups()
		if err != nil {
			t.Fatal(err)
		}
		for _, group := range groups {
			if group != gid {
				gid = group
				break
			}
		}
		if gid == int(owner.Gid) {
			t.Skip("requires another group to distinguish target and staged file ownership")
		}
	}
	if err := os.Chown(path, uid, gid); err != nil {
		t.Fatal(err)
	}
	if err := localRelease(t, path, "1.2.3", nil).run(t.Context(), io.Discard); err != nil {
		t.Fatal(err)
	}
	assertInstalledVersion(t, path, "1.2.3")
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	got := after.Sys().(*syscall.Stat_t)
	if int(got.Uid) != uid || int(got.Gid) != gid {
		t.Errorf("installed uid:gid = %d:%d, want %d:%d", got.Uid, got.Gid, uid, gid)
	}
	lock, err := os.Stat(filepath.Join(filepath.Dir(path), ".tnnl.update.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if lockUID := int(lock.Sys().(*syscall.Stat_t).Uid); lockUID != uid || lock.Mode().Perm()&0o200 == 0 {
		t.Errorf("installation owner %d cannot reopen lock with uid %d and mode %o", uid, lockUID, lock.Mode().Perm())
	}
}
