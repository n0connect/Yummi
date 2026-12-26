//go:build windows

package cli

import (
	"golang.org/x/sys/windows"

	"github.com/n0connect/yummi/internal/apperr"
)

// diskFree returns available disk space in bytes for the given path.
func diskFree(path string) (uint64, error) {
	pathPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, apperr.Wrap(apperr.DiskUnknown, err, "encode windows path")
	}

	var freeBytesAvailable uint64
	if err := windows.GetDiskFreeSpaceEx(pathPtr, &freeBytesAvailable, nil, nil); err != nil {
		return 0, apperr.Wrap(apperr.DiskUnknown, err, "GetDiskFreeSpaceEx")
	}
	return freeBytesAvailable, nil
}
