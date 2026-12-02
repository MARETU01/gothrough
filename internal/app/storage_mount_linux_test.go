package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestStartupKeepsDataBehindNestedBindMount(t *testing.T) {
	base := t.TempDir()
	target := t.TempDir()
	sentinel := writeStorageSentinel(t, target)
	mount := filepath.Join(base, "temp_uploads", "old-session", "nested")
	if err := os.MkdirAll(mount, 0700); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mount(target, mount, "", unix.MS_BIND, ""); errors.Is(err, unix.EPERM) || errors.Is(err, unix.EACCES) {
		t.Skip("bind mount permissions unavailable")
	} else if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := unix.Unmount(mount, 0); err != nil {
			t.Error(err)
		}
	})
	paths, err := PrepareStorage(base)
	if err == nil {
		paths.Close()
	}
	if !errors.Is(err, ErrUnsafeStorage) {
		t.Fatalf("expected startup to reject a nested mount: %v", err)
	}
	checkStorageSentinel(t, sentinel)
}
