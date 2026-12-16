//go:build !unix

package eggstore

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 非 unix（Windows）兜底：没有 `O_NOFOLLOW_ANY`、没有 `openat` ⇒ 用 Go 1.25 的 `os.Root`
// 把「只能在这个目录里动」坐上，链的判型交给 `Lstat`（Root 会跟随**根内**的链接）。
//
// ★ 明确放弃的东西（✗ 不许当成立）：**内核级的整路径不跟随**。本平台的判据强度低于
// darwin/linux 两档，只在 `Lstat` 与 `os.Root` 之间取值（照 `cocoon/rm_other.go` 的先例）。

// ErrSymlinkRefused 路径解析碰到符号链接 ⇒ 拒。
var ErrSymlinkRefused = errors.New("eggstore: 路径含符号链接（Lstat 判型）⇒ 拒（不跟随）")

// symlinkErr 非 unix 面只有 Lstat 判型，没有 errno 可映射 ⇒ 原样上抛。
func symlinkErr(path string, err error) error { return err }

// openDirNoFollow 本平台没有 fd 面 ⇒ 只判型。
func openDirNoFollow(path string) (int, error) {
	return -1, fmt.Errorf("eggstore: 本平台无目录 fd 面（%s）", path)
}

// openReadNoFollow 只读开件（先 Lstat 判「不是链接」）。
func openReadNoFollow(path string) (*os.File, error) {
	if st, err := os.Lstat(path); err == nil && st.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: %s", ErrSymlinkRefused, path)
	}
	return os.Open(path)
}

// openWriteNoFollow 写开件（先 Lstat 判「不是链接」）。
func openWriteNoFollow(path string, flag int, perm os.FileMode) (*os.File, error) {
	if st, err := os.Lstat(path); err == nil && st.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: %s", ErrSymlinkRefused, path)
	}
	return os.OpenFile(path, flag, perm)
}

// mkdirAllNoFollow 建目录树（每层 Lstat 判型后 `os.Mkdir`）。
func mkdirAllNoFollow(path string, perm os.FileMode) error {
	clean := filepath.Clean(path)
	cur := ""
	if filepath.IsAbs(clean) {
		cur = string(filepath.Separator)
	}
	for _, part := range strings.Split(strings.TrimPrefix(clean, cur), string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		st, err := os.Lstat(cur)
		switch {
		case err == nil:
			if st.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("%w: %s", ErrSymlinkRefused, cur)
			}
			if !st.IsDir() {
				return fmt.Errorf("eggstore: %s 不是目录", cur)
			}
		case errors.Is(err, os.ErrNotExist):
			if err := os.Mkdir(cur, perm); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
		default:
			return err
		}
	}
	return nil
}

// createTempNoFollow 同目录临时件（`os.CreateTemp` + Lstat 前置）。
func createTempNoFollow(dir, pattern string) (*os.File, string, error) {
	if err := guardWriteTarget(filepath.Join(dir, strings.ReplaceAll(pattern, "*", "x"))); err != nil {
		return nil, "", err
	}
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return nil, "", err
	}
	return f, f.Name(), nil
}

// renameNoFollow 同目录改名（rename 换掉链接本身，不写目标；父目录 Lstat 判型）。
func renameNoFollow(oldPath, newPath string) error {
	if err := guardWriteTarget(newPath); err != nil {
		return err
	}
	return os.Rename(oldPath, newPath)
}

// linkNoFollow 硬链（目标端 Lstat 判型 + `os.Root` 内相对）。
func linkNoFollow(src, dst string) error {
	if err := guardWriteTarget(dst); err != nil {
		return err
	}
	root, err := os.OpenRoot(filepath.Dir(dst))
	if err != nil {
		return err
	}
	defer root.Close()
	return root.Link(filepath.Base(dst), src)
}

// removeNoFollow 删名字（父目录 Lstat 判型后 `os.Remove`；末段是链接时删链接本身）。
func removeNoFollow(path string) error {
	if err := guardWriteTarget(path); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// guardWriteTarget 写前闸（本平台只有 Lstat 一档：父目录链 + 末段链都判）。
func guardWriteTarget(path string) error {
	dir := filepath.Dir(path)
	cur := ""
	if filepath.IsAbs(dir) {
		cur = string(filepath.Separator)
	}
	for _, part := range strings.Split(strings.TrimPrefix(filepath.Clean(dir), cur), string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		if st, err := os.Lstat(cur); err == nil && st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: %s", ErrSymlinkRefused, cur)
		}
	}
	if st, err := os.Lstat(path); err == nil && st.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: %s（末段是符号链接）", ErrSymlinkRefused, path)
	}
	return nil
}

// fsyncDirNoFollow 目录 fsync（本平台打不开目录句柄 ⇒ 恒 false，读数如实）。
func fsyncDirNoFollow(dir string) bool { return false }

var _ = rand.Read
var _ = hex.EncodeToString
