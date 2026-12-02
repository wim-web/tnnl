//go:build !darwin && !linux

package input

import (
	"errors"
	"os"
)

type templateOriginal struct {
	*os.File
	info os.FileInfo
}

func openTemplateOriginal(path string, observed os.FileInfo) (*templateOriginal, error) {
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !os.SameFile(observed, info) {
		file.Close()
		if err != nil {
			return nil, err
		}
		return nil, errors.New("destination changed before opening")
	}
	return &templateOriginal{File: file, info: info}, nil
}

func (*templateOriginal) copyAccess(*os.File) error { return nil }

func (o *templateOriginal) finishMode(file *os.File) error {
	return file.Chmod(o.info.Mode().Perm())
}

func (o *templateOriginal) checkPath(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(o.info, info) {
		return errors.New("destination changed during replacement")
	}
	// On Windows the original handle must be closed before renaming.
	return o.Close()
}
