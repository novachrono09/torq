//go:build !windows

package main

import "golang.org/x/sys/unix"

func checkDiskSpace(destDir string, requiredBytes int64) (bool, int64) {
	var stat unix.Statfs_t
	if err := unix.Statfs(destDir, &stat); err != nil {
		return true, 0
	}
	free := int64(stat.Bavail) * int64(stat.Bsize)
	if requiredBytes > 0 && free < requiredBytes {
		return false, free
	}
	return true, free
}

func isDirWritable(dir string) bool {
	return unix.Access(dir, unix.W_OK) == nil
}
