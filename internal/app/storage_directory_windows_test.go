package app

import (
	"os/exec"
	"testing"
)

func createStorageDirectoryLink(t *testing.T, name, target string) {
	t.Helper()
	// Directory junctions exercise reparse points without the privilege
	// that Windows requires to create symbolic links.
	if output, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", name, target).CombinedOutput(); err != nil {
		t.Fatalf("create junction: %v (%s)", err, output)
	}
}
