//go:build !windows

package app

import (
	"os"
	"path/filepath"
	"testing"
)

func createStorageDirectoryLink(t *testing.T, name, target string) {
	t.Helper()
	relative, err := filepath.Rel(filepath.Dir(name), target)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(relative, name); err != nil {
		t.Fatal(err)
	}
}
