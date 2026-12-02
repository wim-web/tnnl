//go:build !darwin && !linux

package input

import (
	"context"
	"fmt"
	"os"
)

func ReadInputFile(ctx context.Context, v any, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat input file %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("input file %q must be a regular file on this platform", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open input file %q: %w", path, err)
	}
	defer file.Close()
	return decodeInputFile(v, path, file)
}
