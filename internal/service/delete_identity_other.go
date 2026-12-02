//go:build !linux && !darwin && !freebsd && !windows

package service

import "os"

func observedDeleteIdentity(*os.Root, string, os.FileInfo) [2]uint64 { return [2]uint64{} }
