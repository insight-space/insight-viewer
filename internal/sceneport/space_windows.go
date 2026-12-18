package sceneport

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

func freeBytes(root string) (uint64, error) {
	dir, err := filepath.Abs(root)
	if err != nil {
		return 0, err
	}
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var n uint64
	err = windows.GetDiskFreeSpaceEx(p, &n, nil, nil)
	return n, err
}
