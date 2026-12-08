//go:build unix && !darwin

package session_manager

import "os"

func foregroundOnDevTTY(*os.File) bool { return false }
