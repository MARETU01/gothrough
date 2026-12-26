package app

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/MARETU01/gothrough/internal/utils"
)

// StoragePaths belongs to one application instance, never to process globals.
type StoragePaths struct {
	BaseDir      string
	UploadDir    string
	TempDir      string
	ClipboardDir string
	UploadRoot   *os.Root
	TempRoot     *os.Root
	root         *os.Root
	lock         *os.File
}

var (
	ErrStorageInUse  = errors.New("数据目录已被另一个 GoThrough 进程使用")
	ErrUnsafeStorage = errors.New("存储布局不安全：禁止使用目录链接、重解析点或已更换的目录")
)

// Close releases the directory lock after the application has stopped using it.
func (p StoragePaths) Close() error {
	return errors.Join(p.UploadRoot.Close(), p.TempRoot.Close(), p.root.Close(), p.lock.Close())
}

func (p StoragePaths) OpenClipboardRoot() (*os.Root, error) {
	return openStorageDirectory(p.root, "clipboard", 0700)
}

// PrepareStorage performs startup-only filesystem work after config validation.
func PrepareStorage(dataDir string) (StoragePaths, error) {
	if strings.TrimSpace(dataDir) == "" {
		return StoragePaths{}, fmt.Errorf("数据目录不能为空")
	}
	base, err := filepath.Abs(dataDir)
	if err != nil {
		return StoragePaths{}, fmt.Errorf("解析数据目录: %w", err)
	}
	if err := os.MkdirAll(base, 0755); err != nil {
		return StoragePaths{}, utils.StorageError("创建数据目录失败", err)
	}
	root, err := os.OpenRoot(base + "/.")
	if err != nil {
		return StoragePaths{}, utils.StorageError("打开数据目录失败", err)
	}
	ready := false
	defer func() {
		if !ready {
			root.Close()
		}
	}()
	lock, err := root.OpenFile(".gothrough.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return StoragePaths{}, utils.StorageError("打开数据目录锁失败", err)
	}
	defer func() {
		if !ready {
			_ = lock.Close()
		}
	}()
	// Keep the lock file in place. Closing the handle releases the OS lock.
	if err := lockStorage(lock); err != nil {
		return StoragePaths{}, fmt.Errorf("锁定数据目录 %q: %w", base, err)
	}
	upload := filepath.Join(base, "uploads")
	temp := filepath.Join(base, "temp_uploads")
	clipboard := filepath.Join(base, "clipboard")
	uploadRoot, err := openStorageDirectory(root, "uploads", 0755)
	if err != nil {
		return StoragePaths{}, err
	}
	defer func() {
		if !ready {
			uploadRoot.Close()
		}
	}()
	tempRoot, err := openStorageDirectory(root, "temp_uploads", 0700)
	if err != nil {
		return StoragePaths{}, err
	}
	defer func() {
		if !ready {
			tempRoot.Close()
		}
	}()
	if err := verifySameStorageMount(root, tempRoot); err != nil {
		return StoragePaths{}, err
	}
	// Validate storage before removing any leftover upload sessions.
	if err := utils.CheckStorage(tempRoot, uploadRoot); err != nil {
		return StoragePaths{}, err
	}
	if err := verifyStorageDirectory(root, "uploads", uploadRoot); err != nil {
		return StoragePaths{}, err
	}
	if err := verifyStorageDirectory(root, "temp_uploads", tempRoot); err != nil {
		return StoragePaths{}, err
	}
	if err := verifyStorageBase(base, root); err != nil {
		return StoragePaths{}, err
	}
	if err := cleanupTempUploads(tempRoot); err != nil {
		return StoragePaths{}, err
	}
	if err := verifyStorageDirectory(root, "temp_uploads", tempRoot); err != nil {
		return StoragePaths{}, err
	}
	if err := verifyStorageDirectory(root, "uploads", uploadRoot); err != nil {
		return StoragePaths{}, err
	}
	if err := verifyStorageBase(base, root); err != nil {
		return StoragePaths{}, err
	}
	paths := StoragePaths{
		BaseDir:      base,
		UploadDir:    upload,
		TempDir:      temp,
		ClipboardDir: clipboard,

		root:       root,
		UploadRoot: uploadRoot,
		TempRoot:   tempRoot,
		lock:       lock,
	}
	slog.Info("数据目录已初始化",
		"event", "storage.ready",
		"data_dir", base,
		"upload_dir", upload,
		"temp_dir", temp,
		"clipboard_dir", clipboard,
	)
	ready = true
	return paths, nil
}

func verifyStorageBase(base string, root *os.Root) error {
	opened, err := root.Stat(".")
	if err != nil {
		return utils.StorageError("检查已打开的数据目录失败", err)
	}
	current, err := os.Stat(base)
	if err != nil {
		return utils.StorageError("复核数据目录失败", err)
	}
	if !os.SameFile(current, opened) {
		return fmt.Errorf("%w: %s", ErrUnsafeStorage, base)
	}
	return nil
}

func openStorageDirectory(root *os.Root, name string, mode os.FileMode) (*os.Root, error) {
	if err := root.Mkdir(name, mode); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, utils.StorageError("创建数据目录失败", err)
	}
	return openExistingStorageDirectory(root, name)
}

func openExistingStorageDirectory(root *os.Root, name string) (*os.Root, error) {
	before, err := root.Lstat(name)
	if err != nil {
		return nil, utils.StorageError("检查数据目录失败", err)
	}
	if !plainStorageDirectory(before) {
		return nil, fmt.Errorf("%w: %s", ErrUnsafeStorage, name)
	}
	// Keep the final "." so Unix opens name as a directory component even
	// if it is replaced by a non-directory after Lstat.
	child, err := root.OpenRoot(name + "/.")
	if err != nil {
		return nil, utils.StorageError("打开数据子目录失败", err)
	}
	opened, err := child.Stat(".")
	if err != nil {
		child.Close()
		return nil, utils.StorageError("检查已打开的数据目录失败", err)
	}
	if !os.SameFile(before, opened) {
		child.Close()
		return nil, fmt.Errorf("%w: %s", ErrUnsafeStorage, name)
	}
	if err := verifyStorageDirectory(root, name, child); err != nil {
		child.Close()
		return nil, err
	}
	return child, nil
}

func verifyStorageDirectory(root *os.Root, name string, child *os.Root) error {
	opened, err := child.Stat(".")
	if err != nil {
		return utils.StorageError("检查已打开的数据目录失败", err)
	}
	current, err := root.Lstat(name)
	if err != nil {
		return utils.StorageError("复核数据目录失败", err)
	}
	if !plainStorageDirectory(current) || !plainStorageDirectory(opened) || !os.SameFile(current, opened) {
		return fmt.Errorf("%w: %s", ErrUnsafeStorage, name)
	}
	return nil
}

func plainStorageDirectory(info os.FileInfo) bool {
	return info.Mode().Type() == os.ModeDir && !isReparseDirectory(info)
}

func cleanupTempUploads(dir *os.Root) error {
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return utils.StorageError("读取临时上传目录失败", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if err := removeTempDirectory(dir, entry.Name()); err != nil {
			return utils.StorageError("清理残留上传失败", err)
		}
		slog.Info("残留上传会话已清理",
			"event", "upload.startup_cleanup",
			"session_id", entry.Name(),
		)
	}
	return nil
}

// Walk each approved directory handle and remove only individual entries, so
// recursive removal cannot implicitly cross a mount or Windows reparse point.
func removeTempDirectory(parent *os.Root, name string) error {
	child, err := openExistingStorageDirectory(parent, name)
	if err != nil {
		return err
	}
	defer child.Close()
	if err := verifySameStorageMount(parent, child); err != nil {
		return err
	}
	entries, err := fs.ReadDir(child.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			err = removeTempDirectory(child, entry.Name())
		} else {
			err = child.Remove(entry.Name())
		}
		if err != nil {
			return err
		}
	}
	if err := verifyStorageDirectory(parent, name, child); err != nil {
		return err
	}
	return parent.Remove(name)
}
