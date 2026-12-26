package utils

import (
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

func linkBetweenDirectories(file, _ *os.File, directory *os.File, _, name string) error {
	// FILE_LINK_INFORMATION uses a UTF-16 name relative to RootDirectory.
	// ReplaceIfExists stays zero so publication never overwrites existing data.
	var info struct {
		ReplaceIfExists byte
		RootDirectory   windows.Handle
		FileNameLength  uint32
		FileName        [260]uint16
	}
	encoded, err := windows.UTF16FromString(name)
	if err != nil {
		return err
	}
	if len(encoded) > len(info.FileName) {
		return windows.ERROR_FILENAME_EXCED_RANGE
	}
	info.RootDirectory = windows.Handle(directory.Fd())
	info.FileNameLength = uint32((len(encoded) - 1) * 2)
	copy(info.FileName[:], encoded)
	// Native FileLinkInformation is 11 (the extended variant uses another class).
	err = windows.NtSetInformationFile(
		windows.Handle(file.Fd()),
		&windows.IO_STATUS_BLOCK{},
		(*byte)(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
		11,
	)
	runtime.KeepAlive(file)
	runtime.KeepAlive(directory)
	if status, ok := err.(windows.NTStatus); ok {
		return status.Errno()
	}
	return err
}
