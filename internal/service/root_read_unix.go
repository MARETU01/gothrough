//go:build unix

package service

import (
	"os"

	"golang.org/x/sys/unix"
)

const rootReadFlags = os.O_RDONLY | unix.O_NONBLOCK
