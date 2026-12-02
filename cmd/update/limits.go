package update

import (
	"context"
	"fmt"
	"io"
)

type updateLimits struct {
	archiveBytes   int64
	manifestBytes  int64
	candidateBytes int64
}

func defaultUpdateLimits() updateLimits {
	// With the release flags, a darwin/arm64 build at 4250cca was 13.2 MiB
	// and its archive was 4.6 MiB. The four SHA-256 lines use 362 bytes.
	return updateLimits{
		archiveBytes:   16 << 20,
		manifestBytes:  4 << 10,
		candidateBytes: 32 << 20,
	}
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

func copyLimited(dst io.Writer, src io.Reader, maxBytes int64) error {
	n, err := io.Copy(dst, io.LimitReader(src, maxBytes))
	if err != nil || n < maxBytes {
		return err
	}
	// At the limit, probe for EOF without writing another byte to dst.
	var extra [1]byte
	switch _, err := io.ReadFull(src, extra[:]); err {
	case io.EOF:
		return nil
	case nil:
		return fmt.Errorf("exceeds %d-byte limit", maxBytes)
	default:
		return err
	}
}
