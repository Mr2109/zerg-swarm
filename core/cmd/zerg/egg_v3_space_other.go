//go:build !linux

package main

import "syscall"

// zegFreeBytes —— 非 Linux 走 syscall.Statfs（darwin 字段名不同，只用 Bavail*Bsize）。
func zegFreeBytes(dir string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), nil
}
