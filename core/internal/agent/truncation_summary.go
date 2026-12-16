// truncation_summary.go —— 截断摘要（Mr2109 2026-11-26 采纳：截断必带摘要）。
//
// 背景：16000 字符硬顶时，模型拿到的是残片；残片不能答「有多少行 / 有没有拿到结论」，
// 只能再 `--offset` 拼 2–4 遍（今天实测一次「读全」= 3–4 次往返）。
// 这里补的那一段只回答四件事，不加解释、不给建议之外的推断：
//
//	总行数 / 总字节 / 内容 sha256 前 16 位 / 尾 20 行原文
package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// truncationTailLines —— 摘要里带多少行尾段。
const truncationTailLines = 20

// truncationSummary —— 给定**完整原文**，产出摘要块（调用方负责只拼前缀）。
func truncationSummary(full string) string {
	lines := strings.Split(full, "\n")
	sum := sha256.Sum256([]byte(full))
	head := hex.EncodeToString(sum[:])[:16]

	var b strings.Builder
	fmt.Fprintf(&b, "\n...(output truncated — %d bytes total · %d lines · sha256=%s)", len(full), len(lines), head)
	// 尾段只在「行数确实多到前缀装不下」时才给 —— 否则会把整段重复一遍（单行长串就是这样）。
	start := len(lines) - truncationTailLines
	if start > 0 {
		fmt.Fprintf(&b, "\n--- 尾 %d 行（原文末尾，未截）---\n", len(lines)-start)
		b.WriteString(strings.Join(lines[start:], "\n"))
	}
	return b.String()
}
