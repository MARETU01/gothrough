package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/MARETU01/gothrough/internal/model"
	"github.com/MARETU01/gothrough/internal/service"
)

func TestStorageInitAndCleanup(t *testing.T) {
	dir := t.TempDir()
	temp := filepath.Join(dir, "temp_uploads")
	if err := os.MkdirAll(filepath.Join(temp, "old-session"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(temp, "old-session", "payload"), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(temp, "keep.txt"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	paths, err := PrepareStorage(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = paths.Close() })
	if paths.BaseDir != dir || paths.TempDir != temp || paths.ClipboardDir != filepath.Join(dir, "clipboard") {
		t.Fatal("incorrect data root")
	}
	if _, err := os.Stat(filepath.Join(temp, "old-session")); !os.IsNotExist(err) {
		t.Fatal("old session not cleaned")
	}
	if _, err := os.Stat(filepath.Join(temp, "keep.txt")); err != nil {
		t.Fatal("unrelated file removed")
	}
}

func TestStorageHandoffStaysWithLockedDirectory(t *testing.T) {
	parent := t.TempDir()
	base, original := filepath.Join(parent, "data"), filepath.Join(parent, "original")
	if err := os.Mkdir(original, 0700); err != nil {
		t.Fatal(err)
	}
	// Exchanging the configured link works even on Windows, where an open
	// storage lock prevents renaming its containing directory.
	createStorageDirectoryLink(t, base, original)
	paths, err := PrepareStorage(base)
	if err != nil {
		t.Fatal(err)
	}
	defer paths.Close()
	if err := os.Rename(base, filepath.Join(parent, "previous")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(base, "uploads"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := verifyStorageBase(base, paths.root); !errors.Is(err, ErrUnsafeStorage) {
		t.Fatalf("replacement base not detected: %v", err)
	}
	files := service.NewFileServiceWithRoots(paths.UploadRoot, paths.TempRoot)
	defer files.Close()
	item, err := files.InitSession(model.InitRequest{Filename: "rooted.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := files.CompleteSession(item.SessionID); err != nil {
		t.Fatal(err)
	}
	if list, _, err := files.ListFiles(); err != nil || len(list) != 1 || list[0].Name != "rooted.txt" {
		t.Fatalf("listing moved storage: %v %v", list, err)
	}
	if _, err := os.Stat(filepath.Join(base, "uploads", "rooted.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("replacement directory received a file: %v", err)
	}
	clipboardRoot, err := paths.OpenClipboardRoot()
	if err != nil {
		t.Fatal(err)
	}
	defer clipboardRoot.Close()
	clipboard, err := service.NewClipboardServiceWithRoot(clipboardRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := clipboard.Create("kept with the locked storage"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(original, "clipboard", "history.json")); err != nil {
		t.Fatal(err)
	}
}

func TestStorageInitFailureDoesNotClean(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "temp_uploads", "old-session")
	if err := os.MkdirAll(old, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "uploads"), []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareStorage(dir); err == nil {
		t.Fatal("expected directory error")
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal("failed validation cleaned sessions")
	}
	if err := os.Remove(filepath.Join(dir, "uploads")); err != nil {
		t.Fatal(err)
	}
	paths, err := PrepareStorage(dir)
	if err != nil {
		t.Fatalf("initialization failure left storage locked: %v", err)
	}
	t.Cleanup(func() { _ = paths.Close() })
	if _, err := PrepareStorage(""); err == nil {
		t.Fatal("accepted empty data root")
	}
}

func TestStorageRejectsLinkedTemporaryDirectory(t *testing.T) {
	for _, inside := range []bool{true, false} {
		name := "outside"
		if inside {
			name = "inside"
		}
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			target := filepath.Join(t.TempDir(), "different-directory")
			if inside {
				target = filepath.Join(base, "different-directory")
			}
			sentinel := writeStorageSentinel(t, target)
			temp := filepath.Join(base, "temp_uploads")
			createStorageDirectoryLink(t, temp, target)

			paths, err := PrepareStorage(base)
			if err == nil {
				paths.Close()
				t.Fatal("accepted a linked temporary directory")
			}
			if !errors.Is(err, ErrUnsafeStorage) {
				t.Fatalf("expected unsafe storage error: %v", err)
			}
			if _, err := os.Lstat(temp); err != nil {
				t.Fatalf("directory link was removed or replaced: %v", err)
			}
			checkStorageSentinel(t, sentinel)
		})
	}
}

func TestStartupCleanupRetainsOriginalDirectoryHandle(t *testing.T) {
	base := t.TempDir()
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	temp, err := openStorageDirectory(root, "temp_uploads", 0700)
	if err != nil {
		t.Fatal(err)
	}
	defer temp.Close()
	original := writeStorageSentinel(t, filepath.Join(base, "temp_uploads"))
	if err := root.Rename("temp_uploads", "original"); err != nil {
		t.Fatal(err)
	}
	if err := root.Mkdir("temp_uploads", 0700); err != nil {
		t.Fatal(err)
	}
	if err := verifyStorageDirectory(root, "temp_uploads", temp); !errors.Is(err, ErrUnsafeStorage) {
		t.Fatalf("did not detect a different plain directory: %v", err)
	}
	if err := root.Remove("temp_uploads"); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "different-directory")
	sentinel := writeStorageSentinel(t, target)
	createStorageDirectoryLink(t, filepath.Join(base, "temp_uploads"), target)
	if err := verifyStorageDirectory(root, "temp_uploads", temp); !errors.Is(err, ErrUnsafeStorage) {
		t.Fatalf("did not detect the exchanged directory: %v", err)
	}
	// If the name changes after the last check, the cleanup handle still
	// refers to the approved directory exclusively.
	if err := cleanupTempUploads(temp); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "original", "legacy-session", filepath.Base(original))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("original history was not cleaned: %v", err)
	}
	checkStorageSentinel(t, sentinel)
}

func writeStorageSentinel(t *testing.T, directory string) string {
	t.Helper()
	session := filepath.Join(directory, "legacy-session")
	if err := os.MkdirAll(session, 0700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(session, "sentinel.txt")
	if err := os.WriteFile(sentinel, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	return sentinel
}

func checkStorageSentinel(t *testing.T, path string) {
	t.Helper()
	if data, err := os.ReadFile(path); err != nil || string(data) != "keep" {
		t.Fatalf("sentinel changed: %q, %v", data, err)
	}
}

func TestStorageLockProtectsActiveInstance(t *testing.T) {
	dir := t.TempDir()
	first, err := PrepareStorage(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() })
	session := filepath.Join(first.TempDir, "active-session")
	if err := os.Mkdir(session, 0700); err != nil {
		t.Fatal(err)
	}
	if second, err := PrepareStorage(dir); !errors.Is(err, ErrStorageInUse) {
		if err == nil {
			_ = second.Close()
		}
		t.Fatalf("expected storage in use, got %v", err)
	}
	if _, err := os.Stat(session); err != nil {
		t.Fatalf("competing startup touched the active session: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := PrepareStorage(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = next.Close() })
	if _, err := os.Stat(session); !os.IsNotExist(err) {
		t.Fatalf("new owner did not clean the abandoned session: %v", err)
	}
}
