//go:build darwin || linux

package input

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestTemplateForceRequiresWriteAccess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "template.json")
	writeFixture(t, path, []byte("original"))
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Root or a filesystem ACL can allow writing even at mode 0444.
	probe, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err == nil {
		probe.Close()
		if err := MakeInputFile("new", path, true); err != nil {
			t.Fatalf("kernel allowed writing mode 0444, force returned %v", err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != "\"new\"\n" {
			t.Fatalf("replacement contents = %q, %v", got, err)
		}
		return
	}
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("open mode 0444 for writing: %v", err)
	}
	if err := MakeInputFile("new", path, true); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("replace mode 0444: got %v, want permission denied", err)
	}
	after, err := os.Lstat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("original inode changed: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
		t.Fatalf("original contents = %q, %v", data, err)
	}
}

func TestTemplateForcePreservesWriteOnlyAccessAndOwnership(t *testing.T) {
	path := filepath.Join(t.TempDir(), "template.json")
	writeFixture(t, path, []byte("original"))
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	uid, gid := os.Geteuid(), int(before.Sys().(*syscall.Stat_t).Gid)
	if uid == 0 {
		uid, gid = 12345, 12345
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
	}
	if err := os.Chown(path, uid, gid); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, os.ModeSetgid|os.ModeSticky|0o220); err != nil {
		t.Fatal(err)
	}
	before, err = os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := MakeInputFile("new", path, true); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	stat := after.Sys().(*syscall.Stat_t)
	if int(stat.Uid) != uid || int(stat.Gid) != gid || after.Mode() != before.Mode().Perm() {
		t.Errorf("replacement uid/gid/mode = %d/%d/%v, want %d/%d/%v", stat.Uid, stat.Gid, after.Mode(), uid, gid, before.Mode().Perm())
	}
	if os.SameFile(before, after) {
		t.Error("force wrote the original inode in place")
	}
}

func TestTemplateForceStalePublication(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "file appeared"
		if existing {
			name = "file was replaced"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "template.json")
			staged := filepath.Join(dir, "staged")
			writeFixture(t, staged, []byte("stale"))

			var original *templateOriginal
			if existing {
				writeFixture(t, path, []byte("old"))
				info, err := os.Lstat(path)
				if err != nil {
					t.Fatal(err)
				}
				original, err = openTemplateOriginal(path, info)
				if err != nil {
					t.Fatal(err)
				}
				defer original.Close()
			}
			// A second caller finishes after the first inspected the destination.
			if err := MakeInputFile("winner", path, true); err != nil {
				t.Fatal(err)
			}
			err := publishTemplate(staged, path, original)
			if err == nil || (!existing && !errors.Is(err, fs.ErrExist)) {
				t.Fatalf("stale publication: got %v", err)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != "\"winner\"\n" {
				t.Fatalf("concurrent caller's file = %q, %v", got, err)
			}
		})
	}
}

func TestTemplateForceChangeBeforeOpen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "template.json")
	alias := filepath.Join(dir, "old")
	writeFixture(t, path, []byte("original"))
	observed, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, alias); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(alias, path); err != nil {
		t.Fatal(err)
	}
	if original, err := openTemplateOriginal(path, observed); err == nil {
		original.Close()
		t.Fatal("followed symlink to the originally observed inode")
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		original, err := openTemplateOriginal(path, observed)
		if original != nil {
			original.Close()
		}
		result <- err
	}()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("opened a replacement FIFO")
		}
	case <-time.After(2 * time.Second):
		reader, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		<-result
		t.Fatal("waited for a reader of a replacement FIFO")
	}
}
