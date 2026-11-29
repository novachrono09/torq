//go:build windows

package main

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func checkDiskSpace(destDir string, requiredBytes int64) (bool, int64) {
	ptr, err := windows.UTF16PtrFromString(destDir)
	if err != nil {
		return true, 0
	}
	var freeBytesAvailable, totalBytes, totalFreeBytes uint64
	if err := windows.GetDiskFreeSpaceEx(ptr, &freeBytesAvailable, &totalBytes, &totalFreeBytes); err != nil {
		return true, 0
	}
	free := int64(freeBytesAvailable)
	if requiredBytes > 0 && free < requiredBytes {
		return false, free
	}
	return true, free
}

func isDirWritable(dir string) bool {
	probe := filepath.Join(dir, ".torq_write_probe")
	f, err := os.OpenFile(probe, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return false
	}
	_ = f.Close()
	_ = os.Remove(probe)
	return true
}
