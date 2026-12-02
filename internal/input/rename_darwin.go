package input

import "golang.org/x/sys/unix"

func renameTemplateNoReplace(from, to string) error {
	return unix.RenamexNp(from, to, unix.RENAME_EXCL)
}
