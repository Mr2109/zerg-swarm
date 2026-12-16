//go:build linux

package main

import "syscall"

// zegStatfsMagic —— 取挂载点的文件系统 magic（erofs = 0xE0F5E1E2）。
func zegStatfsMagic(p string) (uint32, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(p, &st); err != nil {
		return 0, err
	}
	return uint32(st.Type), nil
}
