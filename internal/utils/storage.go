package utils

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"uuid"
)

var (
	ErrStorageFull         = errors.New("磁盘可用空间或存储配额不足，请清理文件后重试")
	ErrStoragePermission   = errors.New("存储目录无写入权限，请检查服务账号权限")
	ErrStorageReadOnly     = errors.New("存储目录所在文件系统为只读")
	ErrHardlinkUnsupported = errors.New("临时目录和上传目录必须位于同一文件系统，且支持硬链接")
)

// StorageError adds an actionable reason while preserving the OS error chain.
func StorageError(operation string, err error) error {
	if err == nil {
		return nil
	}
	if reason := storageErrorReason(err); reason != nil {
		return fmt.Errorf("%s: %w: %w", operation, reason, err)
	}
	if errors.Is(err, os.ErrPermission) {
		return fmt.Errorf("%s: %w: %w", operation, ErrStoragePermission, err)
	}
	return fmt.Errorf("%s: %w", operation, err)
}

// CheckStorage probes both already-open directories during startup. Even probe
// creation, linking and removal use the original directories after a rename.
func CheckStorage(temp, upload *os.Root) (err error) {
	source, err := temp.Open(".")
	if err != nil {
		return StorageError("打开临时上传目录失败", err)
	}
	defer source.Close()
	target, err := upload.Open(".")
	if err != nil {
		return StorageError("打开上传目录失败", err)
	}
	defer target.Close()
	name := ".gothrough-check-" + uuid.NewV7().String()
	probe, err := temp.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return StorageError("检查临时目录写入能力失败", err)
	}
	defer func() {
		err = errors.Join(err, StorageError("关闭存储检查文件失败", probe.Close()),
			StorageError("清理存储检查文件失败", temp.Remove(name)))
	}()
	if err := LinkBetweenDirectories(probe, source, target, name, name+".link"); err != nil {
		return StorageError("检查上传目录写入及硬链接能力失败", err)
	}
	return StorageError("清理上传目录检查文件失败", upload.Remove(name+".link"))
}

// CheckStorageInRoot keeps nested upload parents confined during the probe too.
func CheckStorageInRoot(temp, root *os.Root, parent string) error {
	directory, err := root.OpenRoot(filepath.ToSlash(parent) + "/.")
	if err != nil {
		return StorageError("打开上传父目录失败", err)
	}
	defer directory.Close()
	return CheckStorage(temp, directory)
}
