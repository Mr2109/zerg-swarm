package chat

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// spillToolResult —— 把完整工具结果落到 <状态目录>/spillover/<sha1-16>.txt（对标 Hermes P1-工具-1）。
//
// 口径：内容寻址（同内容同路径，幂等）；写失败不让对话失败（调用方降级为纯预览）；
// 目录在状态目录下，天然在写盘允许根内。
func spillToolResult(content string) (string, error) {
	dir := filepath.Join(statepath.Dir(), "spillover")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	sum := sha1.Sum([]byte(content))
	p := filepath.Join(dir, hex.EncodeToString(sum[:])[:16]+".txt")
	// 幂等判据 = **内容相等**，不是字节数相等（2026-12-11 实测：残留件同名同大小但内容不同
	// ⇒ 旧版 size-only 直接返回旧件 ⇒ RecallSpill 校验必报「内容与寻址不一致」）。
	// 不一致 ⇒ 覆盖写（自愈），否则这个名字就永远毒着，读一次报一次。
	if b, err := os.ReadFile(p); err == nil {
		if string(b) == content {
			return p, nil // 已落过（同内容）⇒ 幂等
		}
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		return "", err
	}
	return p, nil
}

// RecallSpill —— spillToolResult 的对称读面：按路径读回冷层原文。
// ★ 必须校验：文件名是内容 sha1 的前 16 hex ⇒ 读回后重算 sha1 前缀比对，
//
//	防止截断碰撞把「另一段内容」当成这一段（父代实测该风险真实存在）。
func RecallSpill(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha1.Sum(b)
	want := strings.TrimSuffix(filepath.Base(path), ".txt")
	if got := hex.EncodeToString(sum[:])[:16]; got != want {
		return "", fmt.Errorf("spill: 内容与寻址不一致（文件 %s ≠ 实算 %s）", want, got)
	}
	return string(b), nil
}
