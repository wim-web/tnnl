package session_manager

import (
	"os"

	"golang.org/x/sys/unix"
)

func foregroundOnDevTTY(tty *os.File) bool {
	// Darwin can reject TIOCGPGRP on /dev/tty. kern.proc.pid reports the
	// foreground group of the controlling terminal, so verify the descriptor first.
	devTTY, err := os.Stat("/dev/tty")
	if err != nil {
		return false
	}
	file, err := tty.Stat()
	if err != nil || !os.SameFile(file, devTTY) {
		return false
	}
	proc, err := unix.SysctlKinfoProc("kern.proc.pid", os.Getpid())
	return err == nil && proc.Eproc.Tpgid > 0 && proc.Eproc.Tpgid == proc.Eproc.Pgid
}
