//go:build darwin || linux

package input

import (
	"context"
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

func ReadInputFile(ctx context.Context, v any, path string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("open input file %q: %w", path, err)
	}
	file, err := os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return fmt.Errorf("open input file %q: %w", path, err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat input file %q: %w", path, err)
	}
	if info.Mode().IsRegular() || info.IsDir() {
		return decodeInputFile(v, path, file)
	}

	fd := int(file.Fd())
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err != nil {
		return fmt.Errorf("inspect input stream %q: %w", path, err)
	}
	if flags&unix.O_NONBLOCK == 0 {
		// Darwin can duplicate an inherited descriptor for /dev/stdin,
		// ignoring the open flags. Restore its shared flags after reading.
		if err := unix.SetNonblock(fd, true); err != nil {
			return fmt.Errorf("prepare input stream %q: %w", path, err)
		}
		defer unix.SetNonblock(fd, false)
	}
	wakeReader, wakeWriter, err := os.Pipe()
	if err != nil {
		return fmt.Errorf("prepare input stream %q: %w", path, err)
	}
	defer wakeReader.Close()
	defer wakeWriter.Close()
	stop := context.AfterFunc(ctx, func() { wakeWriter.Close() })
	defer stop()

	reader := streamReader{ctx: ctx, fd: fd, wake: int(wakeReader.Fd())}
	if info.Mode()&os.ModeNamedPipe != 0 {
		// A new FIFO reader must rendezvous with a writer before treating
		// a zero-byte read as EOF. Inherited stdin is already connected.
		stdin, err := os.Stdin.Stat()
		reader.waitForData = err != nil || !os.SameFile(info, stdin)
	}
	return decodeInputFile(v, path, &reader)
}

type streamReader struct {
	ctx         context.Context
	fd          int
	wake        int
	waitForData bool
}

func (r *streamReader) Read(p []byte) (int, error) {
	for {
		if r.waitForData {
			err := r.wait()
			if err == unix.EINTR {
				continue
			}
			if err != nil {
				return 0, err
			}
		}
		if err := r.ctx.Err(); err != nil {
			return 0, err
		}
		n, err := unix.Read(r.fd, p)
		r.waitForData = err == unix.EAGAIN
		switch err {
		case unix.EAGAIN, unix.EINTR:
			continue
		case nil:
			if n == 0 {
				return 0, io.EOF
			}
			return n, nil
		default:
			return 0, err
		}
	}
}
