//go:build !linux

package main

import "fmt"

// zegStatfsMagic —— 非 Linux 上 EROFS 不存在，直接拒（不给假读数）。
func zegStatfsMagic(p string) (uint32, error) {
	return 0, fmt.Errorf("非 Linux 无 EROFS（%s）", p)
}
