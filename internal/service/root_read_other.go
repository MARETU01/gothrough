//go:build !unix

package service

import "os"

const rootReadFlags = os.O_RDONLY
