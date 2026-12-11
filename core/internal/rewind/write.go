// Package rewind 提供带整件备份的原子写盘与越界保护的回滚。
//
// 写入前若目标已存在，会先把目标整件复制到 `<path>.bak-<yyyymmdd-HHMMSS>-<who>`
// （同目录、权限 0600）；随后用「同目录 tmp 文件 + Sync + Rename」的原子替换写入新内容。
// Undo 仅允许把与目标同目录、且基名以 `.bak-` 开头的备份写回目标，拒绝越界回滚。
//
// 只用标准库。
package rewind

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// WriteResult 记录一次 Write 的结果。
type WriteResult struct {
	Path       string // 目标文件路径
	BackupPath string // 目标写入前已存在时的备份路径；否则为空
	Existed    bool   // 目标写入前是否已存在
	SHA        string // 新内容的 sha256 十六进制全串
}

// Write 在目标已存在时先整件备份，再用原子替换写入 content。
//
// who 为执行者标识（如子会话号）；为空则返回错误（不许无主的写）。
// 若目标已存在：先整件复制到 `<path>.bak-<yyyymmdd-HHMMSS>-<who>`（同目录、权限 0600），Existed=true。
// 写入用原子替换：同目录建 `<path>.tmp-<pid>` → 写 → Sync → Rename 到目标。
// SHA 为新内容的 sha256 十六进制全串。
func Write(path string, content []byte, who string) (WriteResult, error) {
	if who == "" {
		return WriteResult{}, errors.New("rewind: who must not be empty")
	}

	res := WriteResult{Path: path}

	if existed, err := pathExists(path); err != nil {
		return WriteResult{}, err
	} else if existed {
		backup := backupPath(path, who)
		if err := copyWholeFile(path, backup); err != nil {
			return WriteResult{}, fmt.Errorf("rewind: backup %s: %w", backup, err)
		}
		res.BackupPath = backup
		res.Existed = true
	}

	if err := atomicWrite(path, content); err != nil {
		return WriteResult{}, err
	}

	res.SHA = sha256Hex(content)
	return res, nil
}

// Undo 用备份文件以原子替换把 path 还原为备份内容。
//
// who 为空、backupPath 不存在、backupPath 与 path 不同目录、
// 或 backupPath 基名不以 `.bak-` 开头，均返回错误（不静默）。
func Undo(path, backupPath, who string) error {
	if who == "" {
		return errors.New("rewind: who must not be empty")
	}

	info, err := os.Stat(backupPath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("rewind: backup %s does not exist", backupPath)
		}
		return fmt.Errorf("rewind: stat %s: %w", backupPath, err)
	}
	if info.IsDir() {
		return fmt.Errorf("rewind: backup %s is a directory", backupPath)
	}

	// 越界保护：备份必须与目标同目录，且形如 `<目标基名>.bak-…`。
	if filepath.Dir(path) != filepath.Dir(backupPath) {
		return fmt.Errorf("rewind: backup %s is not in the same directory as %s", backupPath, path)
	}
	origBase := filepath.Base(path)
	if !strings.HasPrefix(filepath.Base(backupPath), origBase+".bak-") {
		return fmt.Errorf("rewind: backup %s is not a backup of %s", backupPath, path)
	}

	data, err := os.ReadFile(backupPath)
	if err != nil {
		return fmt.Errorf("rewind: read %s: %w", backupPath, err)
	}
	return atomicWrite(path, data)
}

// atomicWrite 用「同目录 tmp 文件 + Sync + Rename」的原子替换写入 content。
func atomicWrite(path string, content []byte) error {
	tmp := path + ".tmp-" + strconv.Itoa(os.Getpid())
	defer os.Remove(tmp) // 成功重命名后 tmp 已不存在，此处静默清理残留

	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return fmt.Errorf("rewind: create tmp %s: %w", tmp, err)
	}
	if _, err := f.Write(content); err != nil {
		return fmt.Errorf("rewind: write tmp %s: %w", tmp, err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("rewind: sync tmp %s: %w", tmp, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("rewind: close tmp %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("rewind: rename tmp -> %s: %w", path, err)
	}
	return nil
}

// copyWholeFile 把 src 整件复制到 dst，dst 权限设为 0600。
func copyWholeFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

// backupPath 构造备份名：<path>.bak-<yyyymmdd-HHMMSS>-<who>。
func backupPath(path, who string) string {
	ts := time.Now().Format("20060102-150405")
	return path + ".bak-" + ts + "-" + who
}

func sha256Hex(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func pathExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func hasBakPrefix(name string) bool {
	const p = ".bak-"
	return strings.HasPrefix(name, p)
}
