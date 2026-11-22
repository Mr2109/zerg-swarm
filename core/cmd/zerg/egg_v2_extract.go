// egg_v2_extract.go —— v2 蛋解包（本机 macOS 也能用：不解挂载、只读段表 + 按 off/size 取文件）。
//
// 为什么要有它：本机卵库 272G 都是 v2 布局，v3 只能直挂 Linux EROFS ⇒
// 没有这条路径，本机永远升不了 v3（只能把整库搬到 Linux 主机转，代价不可接受）。
//
// ★ 复用纪律（GAP-20261122-03）：解析一律走 core 自己的 `zegParseIndex`（v1/v2 全支持，
// 带 `LinkTarget` 与 `zegRefusePath` 路径安全），本件只负责**写出**，不再自造一份段表解析。
package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// zegEggLayoutOf —— 读头判布局（1=v1 前缀 / 2=v2 段表 / 3=v3 镜像）。
func zegEggLayoutOf(eggPath string) (int, error) {
	f, err := os.Open(eggPath)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	h := make([]byte, 8)
	if _, err := io.ReadFull(f, h); err != nil {
		return 0, err
	}
	if string(h[0:4]) != zegMagic {
		return 0, fmt.Errorf("不是蛋件（magic=%q）", string(h[0:4]))
	}
	return int(binary.LittleEndian.Uint32(h[4:8])), nil
}

// zegExtractV2 —— 把 v2 蛋的段逐段写到 dir（保留相对路径、权限与符号链接）。
//
//	路径安全与链接判定复用 core 既有判据：`zegRefusePath`（拒 `..`/绝对/怪字符）+ 段的 `LinkTarget`。
func zegExtractV2(eggPath, dir string) (int, error) {
	idx, err := zegParseIndex(eggPath)
	if err != nil {
		return 0, fmt.Errorf("解析段表失败: %w", err)
	}
	if idx.Version != 2 {
		return 0, fmt.Errorf("本解包器只吃 v2（现读 version=%d）", idx.Version)
	}
	if len(idx.Entries) == 0 {
		return 0, fmt.Errorf("段表 0 条（空蛋）")
	}
	f, err := os.Open(eggPath)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	n := 0
	for _, e := range idx.Entries {
		if err := zegRefusePath(e.Path); err != nil {
			return n, fmt.Errorf("段路径被拒（%s）: %w", e.Path, err)
		}
		dst := filepath.Join(dir, filepath.FromSlash(e.Path))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return n, err
		}
		// 符号链接段：size=0、无载荷 ⇒ 只建链（绝对链一律拒：会把落点绑死在宿主路径上）
		if e.LinkTarget != "" {
			if filepath.IsAbs(e.LinkTarget) {
				return n, fmt.Errorf("段 %s 是绝对符号链接（%s）⇒ 拒", e.Path, e.LinkTarget)
			}
			_ = os.Remove(dst)
			if err := os.Symlink(e.LinkTarget, dst); err != nil {
				return n, fmt.Errorf("建符号链接 %s 失败: %w", e.Path, err)
			}
			n++
			continue
		}
		if e.Role == "image" {
			continue // v3 才有；v2 不会出现
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			return n, err
		}
		if _, err := io.CopyN(out, io.NewSectionReader(f, e.Off, e.Size), e.Size); err != nil {
			out.Close()
			return n, fmt.Errorf("写 %s 失败: %w", e.Path, err)
		}
		if err := out.Close(); err != nil {
			return n, err
		}
		if e.Mode != 0 {
			_ = os.Chmod(dst, os.FileMode(e.Mode))
		}
		n++
	}
	return n, nil
}
