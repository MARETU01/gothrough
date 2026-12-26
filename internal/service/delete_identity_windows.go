package service

import (
	"os"
	"syscall"
)

func observedDeleteIdentity(root *os.Root, name string, _ os.FileInfo) [2]uint64 {
	// Go maps these combined flags to FILE_READ_ATTRIBUTES on Windows.
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_RDWR, 0)
	if err != nil {
		return [2]uint64{}
	}
	defer file.Close()
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(syscall.Handle(file.Fd()), &info); err != nil {
		return [2]uint64{}
	}
	return [2]uint64{
		uint64(info.VolumeSerialNumber),
		uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow),
	}
}
