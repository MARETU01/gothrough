//go:build !linux

package app

import "os"

func verifySameStorageMount(_, _ *os.Root) error { return nil }
