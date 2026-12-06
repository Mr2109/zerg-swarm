package chat

import (
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"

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
	if st, err := os.Stat(p); err == nil && st.Size() == int64(len(content)) {
		return p, nil // 已落过（同内容）⇒ 幂等
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		return "", err
	}
	return p, nil
}
