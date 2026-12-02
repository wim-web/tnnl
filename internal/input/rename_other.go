//go:build !darwin && !linux

package input

import "errors"

func renameTemplateNoReplace(from, to string) error {
	return errors.ErrUnsupported
}
