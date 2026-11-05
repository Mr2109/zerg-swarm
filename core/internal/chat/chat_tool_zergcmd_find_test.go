// chat_tool_zergcmd_find_test.go — 「找命令用 help --find，不许整页读 help」纠偏判据
// （task-1793000453562621000 · 2026-11-05）
//
// 病灶（真会话统计，改前）：84 个会话共 139 次整页读 help（裸 `zerg help` 或 `zerg help <族>`），
// `help --find` 只有 2 次 —— 且都在用户**点名**要跑它的那一会话（chat_20261104_175738_82908c）。
// 而裸 `zerg help` 现读 126 KB ⇒ 8 KB 上限只把前 8000 字符的残片回给模型。
// ⇒ 判据钉四面：① 工具描述把 --find 写成第一反应；② 明说「别整页读」；
// ③ --find 的口语例子照抄就能发；④ 全量入口（--all）带「仅当用户明确要全量」条件；
// ⑤ 会话权威段（系统提示）与工具描述同口径 —— 两面分家就必然把模型拉回整页读。
package chat

import (
	"strings"
	"testing"
)

// TestZergCmdToolDescPointsToFind — 工具描述必须把「按说法检索」写成找命令的第一反应。
func TestZergCmdToolDescPointsToFind(t *testing.T) {
	desc := zergCmdToolDesc
	if !strings.Contains(desc, "zerg help --find") {
		t.Fatal("工具描述没写 `zerg help --find <词>` —— 模型只会继续整页读 help")
	}
	if !strings.Contains(desc, "别整页读") {
		t.Error("工具描述没明说「别整页读 help」—— 不说死，模型照旧跑裸 help")
	}
	// 口语例子：照抄就能发（中文说法 → --find）
	for _, want := range []string{
		`"看缺口还剩多少" ⇒ "zerg help --find 看缺口 --limit 5"`,
		`"怎么改文件" ⇒ "zerg help --find 改文件"`,
		`"跑测试" ⇒ "zerg help --find 跑测试"`,
	} {
		if !strings.Contains(desc, want) {
			t.Errorf("工具描述缺口语例子 %q", want)
		}
	}
	// 全量入口必须带条件（否则模型把 --all 当普通查命令，又回到整页读）
	if !strings.Contains(desc, "只有用户明确要全量命令树时") {
		t.Error("`zerg help --all` 没标「仅当用户明确要全量命令树时才用」")
	}
	// --find 也可能上万字节（实测 `--find 看缺口` 10.9 KB）⇒ 必须给收窄档
	if !strings.Contains(desc, "--limit 5") {
		t.Error("没给 --find 的收窄档（--limit <N>）—— 实测 `--find 看缺口` 10.9 KB、`--find 改文件` 7.9 KB，都逼近 8 KB 上限")
	}
	t.Logf("工具描述 %d 字符", len([]rune(desc)))
}

// TestZergOnlyPromptSectionPointsToFind — 会话权威段（系统提示）不许再把「整页读 help」列在首位。
func TestZergOnlyPromptSectionPointsToFind(t *testing.T) {
	sec := zergOnlyPromptSection()
	if !strings.Contains(sec, "zerg help --find <词>") {
		t.Errorf("会话权威段没把 --find 写成找命令的正门：\n%s", sec)
	}
	if strings.Contains(sec, "zerg help（全命令树）") {
		t.Errorf("会话权威段仍把「整页读 help」列在第一项 —— 与工具描述口径相反：\n%s", sec)
	}
	if !strings.Contains(sec, "别整页读") {
		t.Error("会话权威段没写「别整页读 zerg help」")
	}
}
