// chat_prompt_find_test.go — 基础系统提示的「找命令」口径判据（task-1793000453562621000）
//
// 病灶（真会话统计 2026-11-05）：84 个会话共 139 次整页读 help（裸 help 18 · 族页 112 · --all/--json 9），
// `help --find` 只有 2 次。这张基础提示原写「不确定有什么命令就先跑 zerg help（全命令树）」
// —— 正是把模型往整页读上推的那一句（裸 help 现读 126 KB / 469 行，工具只回前 8000 字符）。
// ⇒ 判据：不许再把整页读写成第一反应；--find 必须可见；「别整页读」必须说出口。
package api

import (
	"strings"
	"testing"
)

func TestChatSystemPromptPointsToFind(t *testing.T) {
	p := chatSystemPromptResolved()
	if !strings.Contains(p, "zerg help --find") {
		t.Fatal("基础系统提示没写 `zerg help --find <词>` —— 模型只会继续整页读 help")
	}
	if strings.Contains(p, "zerg help（全命令树）") {
		t.Error("基础系统提示仍写「先跑 zerg help（全命令树）」（把模型往整页读上推的那一句）")
	}
	if !strings.Contains(p, "别整页读") {
		t.Error("基础系统提示没明说「别整页读 zerg help」")
	}
}
