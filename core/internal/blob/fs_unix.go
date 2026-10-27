//go:build darwin || linux

package blob

import (
	"os"
	"syscall"
)

// fsyncDir —— rename 之后必须 fsync **父目录**，否则崩溃后目录项可能丢（rename 的原子性
// 只保证「旧名或新名」，不保证「新名活过掉电」）。
func fsyncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// flockEx —— 阻塞独占锁（调用方 Close 释放；与仓内既有 flock 用法同口径）。
func flockEx(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
}

func funlock(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}

// devOf —— 取路径所在设备号；跨卷判定用它（硬链跨卷 = EXDEV）。
func devOf(path string) (uint64, error) {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return 0, err
	}
	return uint64(st.Dev), nil
}

// nlinkOf —— 硬链数（GC 只把它当提示，不当真源）。
func nlinkOf(path string) (uint64, error) {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return 0, err
	}
	return uint64(st.Nlink), nil
}
