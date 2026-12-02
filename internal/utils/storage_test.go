package utils

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestStorageProbeAndCleanup(t *testing.T) {
	dir := t.TempDir()
	temp, target := filepath.Join(dir, "temp"), filepath.Join(dir, "target")
	for _, path := range []string{temp, target} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	source, err := os.OpenRoot(temp)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	destination, err := os.OpenRoot(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckStorage(source, destination); err != nil {
		destination.Close()
		t.Fatal(err)
	}
	destination.Close()
	for _, path := range []string{temp, target} {
		entries, err := os.ReadDir(path)
		if err != nil || len(entries) != 0 {
			t.Fatalf("probe files leaked: %v %v", entries, err)
		}
	}
	if err := CheckStorage(source, destination); err == nil {
		t.Fatal("accepted closed target")
	}
	entries, err := os.ReadDir(temp)
	if err != nil || len(entries) != 0 {
		t.Fatal("failed probe leaked source")
	}
}

func TestStorageErrorPreservesCause(t *testing.T) {
	cause := &os.PathError{Op: "open", Path: "private", Err: os.ErrPermission}
	err := StorageError("写入失败", cause)
	if !errors.Is(err, ErrStoragePermission) || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("cause lost: %v", err)
	}
	var pathError *os.PathError
	if !errors.As(err, &pathError) {
		t.Fatal("path error lost")
	}
	if StorageError("ok", nil) != nil {
		t.Fatal("nil became an error")
	}
}

func TestStartupProbeUsesOriginalDirectoryHandles(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, name := range []string{"source", "target"} {
		if err := root.Mkdir(name, 0700); err != nil {
			t.Fatal(err)
		}
	}
	source, err := root.OpenRoot("source")
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	target, err := root.OpenRoot("target")
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	for _, name := range []string{"source", "target"} {
		if err := root.Rename(name, name+"-moved"); err != nil {
			t.Fatal(err)
		}
	}
	if err := CheckStorage(source, target); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"source", "target"} {
		if entries, err := os.ReadDir(filepath.Join(dir, name+"-moved")); err != nil || len(entries) != 0 {
			t.Fatalf("probe files leaked: %v %v", entries, err)
		}
	}
}
