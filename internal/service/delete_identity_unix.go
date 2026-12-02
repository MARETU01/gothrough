//go:build linux || darwin || freebsd

package service

import (
	"os"
	"syscall"
)

func observedDeleteIdentity(_ *os.Root, _ string, info os.FileInfo) [2]uint64 {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return [2]uint64{uint64(stat.Dev), uint64(stat.Ino)}
	}
	return [2]uint64{}
}
