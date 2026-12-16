//go:build darwin || linux

package blob

import (
	"errors"
	"fmt"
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

// openNoFollow —— 只读打开且**不跟随**符号链接（`O_NOFOLLOW`），开完再 fstat 复核是普通文件。
//
// ★ 为什么必须在内核层挡：`os.Lstat` 之后再 `os.Open` 是两跳，中间那条缝正好够
// 投毒者把对象名换成链接（TOCTOU）——CAS 的「名字 = 内容」这条前提就断了。
// `O_NOFOLLOW` 让「是链接」在内核里变成一次失败的系统调用，没有缝可插。
// Linux/darwin 对链接报 ELOOP ⇒ 调用方按 errno 判词，不靠猜。
func openNoFollow(path string) (*os.File, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(fd), path)
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		f.Close()
		return nil, &os.PathError{Op: "fstat", Path: path, Err: err}
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		f.Close()
		return nil, fmt.Errorf("%w: %s", errNotRegular, path)
	}
	return f, nil
}

// isLinkErr — O_NOFOLLOW 撞上链接时内核给的 errno（Linux/darwin 都是 ELOOP）。
func isLinkErr(err error) bool { return errors.Is(err, syscall.ELOOP) }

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
