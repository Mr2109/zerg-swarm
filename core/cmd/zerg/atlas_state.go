package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// atlasStateDir 返回 <状态根>/atlas，不创建目录。
//
// ★ 2026-12-08：改用 statepath.Dir()（唯一真源，认 ZERG_STATE_DIR）。
// 改前是硬编码 `~/.zerg/state/atlas` —— 一旦有人用 ZERG_STATE_DIR 隔离（测试、换机），
// atlas 仍写回家目录 ⇒ **同一状态双份**，且隔离测试会污染真机状态盘。
func atlasStateDir() string {
	return filepath.Join(statepath.Dir(), "atlas")
}

// atlasAtomicWrite 原子写入文件。
func atlasAtomicWrite(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".atlas-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时文件: %w", err)
	}
	name := tmp.Name()
	cleanup := func() { _ = os.Remove(name) }

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		cleanup()
		return fmt.Errorf("写入临时文件: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		cleanup()
		return fmt.Errorf("同步临时文件: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("关闭临时文件: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		cleanup()
		return fmt.Errorf("重命名到目标: %w", err)
	}

	// 刷盘父目录，失败忽略
	if f, err := os.Open(dir); err == nil {
		_ = f.Sync()
		_ = f.Close()
	}
	return nil
}

// atlasEnsureDir 建状态目录（0700）；已存在不算错。
func atlasEnsureDir() error {
	if err := os.MkdirAll(atlasStateDir(), 0o700); err != nil {
		return fmt.Errorf("建状态目录: %w", err)
	}
	return nil
}

// atlasLock 取进程独占锁，失败返回 "已有实例在跑"。
func atlasLock() (release func(), err error) {
	if err := atlasEnsureDir(); err != nil {
		return nil, err
	}
	fd, err := os.OpenFile(filepath.Join(atlasStateDir(), "atlas.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("打开锁文件: %w", err)
	}
	if err := syscall.Flock(int(fd.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = fd.Close()
		if err == syscall.EWOULDBLOCK || err == syscall.EAGAIN {
			return nil, fmt.Errorf("已有实例在跑: %w", err)
		}
		return nil, fmt.Errorf("加锁失败: %w", err)
	}
	return func() {
		_ = syscall.Flock(int(fd.Fd()), syscall.LOCK_UN)
		_ = fd.Close()
	}, nil
}
