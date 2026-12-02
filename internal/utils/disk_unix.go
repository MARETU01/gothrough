//go:build linux || darwin || freebsd

package utils

import (
	"os"
	"runtime"
	"syscall"
)

func diskSpace(path string) (total, free, available uint64, err error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, 0, 0, err
	}
	return filesystemCapacity(stat)
}

func directoryDiskSpace(directory *os.File) (total, free, available uint64, err error) {
	var stat syscall.Statfs_t
	err = syscall.Fstatfs(int(directory.Fd()), &stat)
	runtime.KeepAlive(directory)
	if err != nil {
		return 0, 0, 0, err
	}
	return filesystemCapacity(stat)
}

func filesystemCapacity(stat syscall.Statfs_t) (total, free, available uint64, err error) {
	blockSize := uint64(stat.Bsize)
	return stat.Blocks * blockSize, stat.Bfree * blockSize, uint64(stat.Bavail) * blockSize, nil
}
