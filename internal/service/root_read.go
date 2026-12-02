package service

import "os"

func openDirectoryRoot(dir string) (*os.Root, error) {
	// A trailing "." requires dir to resolve as a directory on Unix.
	if dir != "" {
		dir += "/."
	}
	return os.OpenRoot(dir)
}

func openRegularFile(root *os.Root, name string) (*os.File, os.FileInfo, error) {
	// On Unix, a blocking open can wait for the writer of a FIFO before
	// we get a file handle to check. O_NONBLOCK has no effect on regular files.
	file, err := root.OpenFile(name, rootReadFlags, 0)
	if err != nil {
		return nil, nil, err
	}
	return checkRegularFile(file)
}

// checkRegularFile takes ownership of the handle on failure.
func checkRegularFile(file *os.File) (*os.File, os.FileInfo, error) {
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		file.Close()
		return nil, nil, ErrFileInaccessible
	}
	return file, info, nil
}
