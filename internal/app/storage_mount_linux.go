package app

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

func verifySameStorageMount(parent, child *os.Root) error {
	parentMount, err := storageMountID(parent)
	if err != nil {
		return err
	}
	childMount, err := storageMountID(child)
	if err != nil {
		return err
	}
	if parentMount != childMount {
		return fmt.Errorf("%w: %s 使用了独立挂载", ErrUnsafeStorage, child.Name())
	}
	return nil
}

func storageMountID(root *os.Root) (uint64, error) {
	f, err := root.Open(".")
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var stat unix.Statx_t
	if err := unix.Statx(int(f.Fd()), "", unix.AT_EMPTY_PATH, unix.STATX_MNT_ID, &stat); err == nil &&
		stat.Mask&unix.STATX_MNT_ID != 0 {
		return stat.Mnt_id, nil
	}
	// Older Linux kernels can expose the mount ID through this open descriptor.
	data, err := os.ReadFile(fmt.Sprintf("/proc/self/fdinfo/%d", f.Fd()))
	if err != nil {
		return 0, fmt.Errorf("%w: 无法核实目录挂载: %w", ErrUnsafeStorage, err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if value, ok := strings.CutPrefix(line, "mnt_id:"); ok {
			return strconv.ParseUint(strings.TrimSpace(value), 10, 64)
		}
	}
	return 0, fmt.Errorf("%w: 无法核实目录挂载", ErrUnsafeStorage)
}
