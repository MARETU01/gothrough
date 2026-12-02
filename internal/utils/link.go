package utils

import (
	"os"
	"path/filepath"
)

// LinkBetweenDirectories publishes without overwriting a destination or
// resolving either directory anew by its original pathname.
func LinkBetweenDirectories(file, source, target *os.File, name, targetName string) error {
	for _, base := range []string{name, targetName} {
		if base == "." || base == "" || filepath.Base(base) != base || !filepath.IsLocal(base) {
			return os.ErrInvalid
		}
	}
	if err := linkBetweenDirectories(file, source, target, name, targetName); err != nil {
		return &os.LinkError{Op: "link", Old: name, New: targetName, Err: err}
	}
	return nil
}
