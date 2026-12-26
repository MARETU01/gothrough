package service

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"uuid"
)

// writeClipboardFile replaces a private clipboard file only after a successful,
// synced write. Metadata commits and image rollback belong to the caller. Text
// editing deliberately keeps its separate os.Root-based publication path.
func writeClipboardFile(target, pattern string, write func(io.Writer) error) error {
	root, err := openDirectoryRoot(filepath.Dir(target))
	if err != nil {
		return err
	}
	defer root.Close()
	return writeClipboardRootFile(root, filepath.Base(target), pattern, write)
}

func writeClipboardRootFile(root *os.Root, target, pattern string, write func(io.Writer) error) error {
	name := strings.Replace(pattern, "*", uuid.NewV7().String(), 1)
	file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if err := root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("清理剪贴板临时文件失败",
				"event", "clipboard.cleanup_failed",
				"error", err,
			)
		}
	}()
	defer file.Close()
	if err := write(file); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return root.Rename(name, target)
}
