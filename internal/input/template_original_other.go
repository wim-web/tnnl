//go:build !darwin && !linux

package input

import (
	"errors"
	"fmt"
	"os"
)

type templateOriginal struct{ *os.File }

func openTemplateOriginal(string, os.FileInfo) (*templateOriginal, error) {
	return nil, fmt.Errorf("preserving file access controls on this platform: %w", errors.ErrUnsupported)
}

func (*templateOriginal) copyAccess(*os.File) error { return errors.ErrUnsupported }
func (*templateOriginal) finishMode(*os.File) error { return errors.ErrUnsupported }
func (*templateOriginal) checkPath(string) error    { return errors.ErrUnsupported }
