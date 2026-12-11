//go:build linux

package main

import "syscall"

// zegFreeBytes —— 目标目录所在盘的可用字节（linux）。
func zegFreeBytes(dir string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), nil
}
