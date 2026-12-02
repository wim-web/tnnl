package input

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestTemplateForceLinuxACL(t *testing.T) {
	const access = "system.posix_acl_access"
	const noID = ^uint32(0)
	// Linux posix_acl_xattr_header and its entries are little endian.
	acl := binary.LittleEndian.AppendUint32(nil, 2)
	for _, e := range []struct {
		tag, perm uint16
		id        uint32
	}{
		{1, 6, noID},  // owner
		{2, 4, 12345}, // named user
		{4, 0, noID},  // owning group
		{16, 4, noID}, // mask
		{32, 0, noID}, // other
	} {
		acl = binary.LittleEndian.AppendUint16(acl, e.tag)
		acl = binary.LittleEndian.AppendUint16(acl, e.perm)
		acl = binary.LittleEndian.AppendUint32(acl, e.id)
	}
	for _, extended := range []bool{true, false} {
		name := "remove inherited ACL"
		if extended {
			name = "preserve named user and mask"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "template.json")
			writeFixture(t, path, []byte("original"))
			target, attr := dir, "system.posix_acl_default"
			if extended {
				target, attr = path, access
			}
			if err := unix.Setxattr(target, attr, acl, 0); err != nil {
				if errors.Is(err, unix.EOPNOTSUPP) {
					t.Skip("test filesystem does not support POSIX ACLs")
				}
				t.Fatal(err)
			}
			if err := MakeInputFile("new", path, true); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, len(acl))
			n, err := unix.Getxattr(path, access, buf)
			if extended {
				if err != nil || !bytes.Equal(buf[:n], acl) {
					t.Errorf("replacement POSIX ACL = %x, %v, want %x", buf, err, acl)
				}
			} else if !errors.Is(err, unix.ENODATA) {
				t.Errorf("replacement has an inherited POSIX ACL: %x, %v", buf, err)
			}
		})
	}
}

func TestTemplateForceRefusesUnsupportedSecurityMetadata(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("setting a trusted xattr requires privilege")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "template.json")
	writeFixture(t, path, []byte("original"))
	if err := unix.Setxattr(path, "trusted.template-test", []byte("private"), 0); err != nil {
		if err == unix.EOPNOTSUPP || err == unix.EPERM {
			t.Skipf("test filesystem cannot set trusted xattrs: %v", err)
		}
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := MakeInputFile("new", path, true); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("replace file with trusted xattr: got %v, want unsupported", err)
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("original inode changed: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "original" {
		t.Fatalf("original contents = %q, %v", got, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("directory after refusal = %v, %v", entries, err)
	}
}
