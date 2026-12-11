//go:build darwin

package main

import "syscall"

// statfsTypeName —— darwin 的 Statfs_t 带定长 `Fstypename`（如 apfs / nfs）。
// 尾部是 NUL ⇒ 截断到第一个 0（✗ 原样吐出去会印成 `apfs\0\0…`）。
func statfsTypeName(s syscall.Statfs_t) string {
	b := make([]byte, 0, len(s.Fstypename))
	for _, c := range s.Fstypename {
		if c == 0 {
			break
		}
		b = append(b, byte(c))
	}
	return string(b)
}
