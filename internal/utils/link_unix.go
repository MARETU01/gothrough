//go:build linux || darwin || freebsd

package utils

import (
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

func linkBetweenDirectories(_ *os.File, source, target *os.File, name, targetName string) error {
	err := unix.Linkat(int(source.Fd()), name, int(target.Fd()), targetName, 0)
	runtime.KeepAlive(source)
	runtime.KeepAlive(target)
	return err
}
