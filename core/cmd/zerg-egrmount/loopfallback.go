//go:build linux

package main

// 老内核兜底：内核不认 erofs 的 fsoffset 挂载参数时（实测 Ubuntu 6.8 报
// `erofs: Unknown parameter 'fsoffset'`），把蛋件按偏移绑到 loop 设备上再常规挂 erofs。
// 语义与直挂一致：只读 + nosuid + nodev；卸载后 loop 设备随 LO_FLAGS_AUTOCLEAR 释放。

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

const (
	loopCtlGetFree  = 0x4C82
	loopSetFd       = 0x4C00
	loopClrFd       = 0x4C01
	loopSetStatus64 = 0x4C04 // LOOP_SET_STATUS64（0x4C0A 是 LOOP_CONFIGURE，别再混）
	loopFlagReadOK  = 0x1
	loopFlagAutoClr = 0x4
)

type loopInfo64 struct {
	Device         uint64
	Inode          uint64
	Rdevice        uint64
	Offset         uint64
	Sizelimit      uint64
	Number         uint32
	EncryptType    uint32
	EncryptKeySize uint32
	Flags          uint32
	FileName       [64]byte
	CryptName      [64]byte
	EncryptKeyArea [32]uint64
	Init           [2]uint64
	Reserved       [4]uint64
}

func ioctlPtr(fd uintptr, req uintptr, arg unsafe.Pointer) error {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg))
	if e != 0 {
		return e
	}
	return nil
}

// loopBackingFile 读内核记录的 loop 设备后端文件（/sys/block/loopN/loop/backing_file）。
// 非 /dev/loopN 或读不到 ⇒ 返回空串与错误。
func loopBackingFile(dev string) (string, error) {
	name := strings.TrimPrefix(strings.TrimSpace(dev), "/dev/")
	if !strings.HasPrefix(name, "loop") {
		return "", fmt.Errorf("不是 loop 设备: %q", dev)
	}
	b, err := os.ReadFile("/sys/block/" + name + "/loop/backing_file")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// mountViaLoop 把蛋件按 fsOff 绑定到空闲 loop 设备，再以常规 erofs 挂到 mntAbs。
func mountViaLoop(eggAbs, mntAbs string, fsOff int64, flags uintptr) error {
	ctl, err := os.OpenFile("/dev/loop-control", os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("打开 /dev/loop-control: %w", err)
	}
	defer ctl.Close()
	n, _, e := syscall.Syscall(syscall.SYS_IOCTL, ctl.Fd(), loopCtlGetFree, 0)
	if e != 0 {
		return fmt.Errorf("LOOP_CTL_GET_FREE: %v", e)
	}
	dev := fmt.Sprintf("/dev/loop%d", int(n))
	lf, err := os.OpenFile(dev, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("打开 %s: %w", dev, err)
	}
	defer lf.Close()
	ef, err := os.Open(eggAbs)
	if err != nil {
		return fmt.Errorf("打开蛋件: %w", err)
	}
	defer ef.Close()
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, lf.Fd(), loopSetFd, ef.Fd()); e != 0 {
		return fmt.Errorf("LOOP_SET_FD(%s): %v", dev, e)
	}
	info := loopInfo64{Offset: uint64(fsOff), Flags: loopFlagReadOK | loopFlagAutoClr}
	if err := ioctlPtr(lf.Fd(), loopSetStatus64, unsafe.Pointer(&info)); err != nil {
		_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, lf.Fd(), loopClrFd, 0)
		return fmt.Errorf("LOOP_SET_STATUS64: %w", err)
	}
	if err := syscall.Mount(dev, mntAbs, "erofs", flags, ""); err != nil {
		_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, lf.Fd(), loopClrFd, 0)
		return fmt.Errorf("loop 上 mount(2) 失败: %v", err)
	}
	// 挂后校验：magic 必须是 erofs；backing_file 必须指回这枚蛋件。
	var st syscall.Statfs_t
	if err := syscall.Statfs(mntAbs, &st); err != nil || uint32(st.Type) != 0xE0F5E1E2 {
		_ = syscall.Unmount(mntAbs, 0)
		return fmt.Errorf("校验失败：statfs magic=0x%X（应为 0xE0F5E1E2）", uint32(st.Type))
	}
	if bf, err := loopBackingFile(dev); err != nil || bf != eggAbs {
		_ = syscall.Unmount(mntAbs, 0)
		return fmt.Errorf("校验失败：loop backing_file=%q（应为 %q）", bf, eggAbs)
	}
	fmt.Printf("已挂载 %s → %s（loop=%s · fsoffset=%d · ro · 老内核兜底）\n", eggAbs, mntAbs, dev, fsOff)
	return nil
}
