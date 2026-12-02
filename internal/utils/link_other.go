//go:build !windows && !linux && !darwin && !freebsd

package utils

import "os"

func linkBetweenDirectories(_, _, _ *os.File, _, _ string) error {
	return ErrHardlinkUnsupported
}
