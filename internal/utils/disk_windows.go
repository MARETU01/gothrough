package utils

import (
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var getDiskFreeSpaceEx = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")

func directoryDiskSpace(directory *os.File) (total, free, available uint64, err error) {
	buffer := make([]uint16, 260)
	for {
		n, err := windows.GetFinalPathNameByHandle(windows.Handle(directory.Fd()), &buffer[0], uint32(len(buffer)), 0)
		runtime.KeepAlive(directory)
		if err != nil {
			return 0, 0, 0, err
		}
		if int(n) < len(buffer) {
			return diskSpace(windows.UTF16ToString(buffer[:n]))
		}
		buffer = make([]uint16, n+1)
	}
}

func diskSpace(path string) (total, free, available uint64, err error) {
	pathPtr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, 0, err
	}
	if err := getDiskFreeSpaceEx.Find(); err != nil {
		return 0, 0, 0, err
	}
	result, _, callErr := getDiskFreeSpaceEx.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		uintptr(unsafe.Pointer(&available)),
		uintptr(unsafe.Pointer(&total)),
		uintptr(unsafe.Pointer(&free)),
	)
	if result == 0 {
		return 0, 0, 0, callErr
	}
	return total, free, available, nil
}
