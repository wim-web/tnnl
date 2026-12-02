package input

import (
	"errors"
	"os"
)

func publishTemplate(staged, path string, original *templateOriginal) error {
	if original != nil {
		if err := original.checkPath(path); err != nil {
			return err
		}
		return os.Rename(staged, path)
	}

	err := renameTemplateNoReplace(staged, path)
	if !errors.Is(err, errors.ErrUnsupported) {
		return err
	}
	// Older filesystems may support atomic hard links but not exclusive rename.
	if err := os.Link(staged, path); err != nil {
		return err
	}
	_ = os.Remove(staged)
	return nil
}
