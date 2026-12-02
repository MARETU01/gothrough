//go:build !windows

package app

import "os"

func isReparseDirectory(os.FileInfo) bool { return false }
