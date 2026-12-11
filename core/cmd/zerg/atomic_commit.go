package main

// atomic_commit.go — 换件提交器（q19/q20 · GAP-20261102-03 / GAP-20261102-04）。
//
// 换件不是「os.Rename 一下就完了」，四步缺一不可，且**每步错误都必须外传**：
//   ① 权限跟随目标件：临时件默认 0600/0644，直接顶上会把原件的权限改掉；
//   ② 整件落盘：File.Sync 只把数据交给内核，macOS 上还要 F_FULLFSYNC 才真到盘；
//   ③ rename 顶上；
//   ④ 目录项落盘：不刷目录，掉电后 rename 可能整个丢失（文件内容在、名字不在）。
//
// 为什么错误不许吞：`_ = f.Sync()` 这类写法在掉电时才暴露，等于「静默地允诺了从未发生的持久化」。

import (
	"fmt"
	"os"
	"path/filepath"
)

// awCommit — 把 tmp 顶上 targetAbs。任何一步失败都返回错误（调用方必须据此报错，不许当成功）。
func awCommit(tmp, targetAbs string) error {
	mode := os.FileMode(0o644)
	if st, err := os.Stat(targetAbs); err == nil {
		mode = st.Mode().Perm()
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return fmt.Errorf("chmod 临时件失败：%w", err)
	}

	f, err := os.OpenFile(tmp, os.O_RDONLY, 0)
	if err != nil {
		return fmt.Errorf("打开临时件失败：%w", err)
	}
	if err := awFullSync(f); err != nil {
		_ = f.Close()
		return fmt.Errorf("同步临时件失败：%w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("关闭临时件失败：%w", err)
	}

	if err := os.Rename(tmp, targetAbs); err != nil {
		return fmt.Errorf("rename 失败：%w", err)
	}

	d, err := os.Open(filepath.Dir(targetAbs))
	if err != nil {
		return fmt.Errorf("打开目录失败：%w", err)
	}
	defer func() { _ = d.Close() }()
	if err := awFullSync(d); err != nil {
		return fmt.Errorf("同步目录失败：%w", err)
	}
	return nil
}
