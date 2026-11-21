//go:build linux

package main

import "syscall"

// statfsTypeName —— linux 的 Statfs_t 没有文件系统名，只有 magic 数字（Type）。
// 本函数按「拿不到名字就留空」的既有口径返回空串（✗ 拿 magic 硬编一张表：
// 那是猜，且随内核增长必然陈旧）。
func statfsTypeName(s syscall.Statfs_t) string { return "" }
