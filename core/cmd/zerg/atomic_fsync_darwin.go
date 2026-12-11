//go:build darwin

package main

import (
	"os"
	"syscall"
)

// awFullSync — macOS 上 File.Sync 只到内核缓存；F_FULLFSYNC 才要求设备把缓存刷到介质。
//
// 为什么用 Syscall 而不是 FcntlInt：FcntlInt 在 golang.org/x/sys/unix，标准库
// syscall 包里没有（darwin 上只有 FcntlFlock）。这里直接走 SYS_FCNTL，零新依赖。
func awFullSync(f *os.File) error {
	_, _, errno := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), uintptr(syscall.F_FULLFSYNC), 0)
	if errno == 0 {
		return nil
	}
	// 文件系统不支持 F_FULLFSYNC（如某些网络卷）⇒ 退回 fsync，语义仍强于「不刷」。
	return f.Sync()
}
