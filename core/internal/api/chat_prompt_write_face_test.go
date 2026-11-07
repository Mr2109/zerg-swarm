// chat_prompt_write_face_test.go — 写面声明回归牙（2026-11-06）
//
// 病灶：edge-node 会话 chat_20261106_175819_2580cb 里蛋自述「无文件写入/编辑工具 ⇒ 只能提建议」，
// 而角色闸其实放行（ZERG_SUBAGENT_SESSION 非空 ⇒ 放行，已真跑验证）。读了提示词只有一行
// 「没有 bash/read/write/edit」⇒ 蛋从不试。本格钉住：提示词必须**明确说能写**，且不出现含糊话。
package api

import (
	"strings"
	"testing"
)

var eggVaguePhrases = []string{
	"可能可以", "或许可以", "也许可以", "也许能", "大概可以", "可能能写",
	"不确定能不能写", "你可能可以", "如果不能写", "或许不能",
}

func TestSystemPromptTellsEggItCanWrite(t *testing.T) {
	p := chatSystemPrompt

	// ① 两串硬要件：写命令名与定点替换旗标（缺一 ⇒ 蛋仍以为只能读）
	for _, kw := range []string{"fs write", "--replace"} {
		if !strings.Contains(p, kw) {
			t.Fatalf("系统提示不含 %q —— 蛋读不到「能写」的证据", kw)
		}
	}

	// ② 用法要件：**两条道**各自成句（对话父进程 / 被派单的子代理）+ 干跑纪律
	//
	// 2026-11-07 修正：旧版只钉「--by subagent:<你的id>」这一条道，结果对话（父进程）
	// 照做必 rc=2（缺 ZERG_SUBAGENT_SESSION）⇒ 两次各 30 分钟、0 写入。现在两条道都在提示里。
	for _, kw := range []string{
		"zerg fs write <件> --content-file <件> --yes", // 对话（父进程）道
		"--by subagent:<id>",                         // 子代理道
		"ZERG_SUBAGENT_SESSION",
		"--replace <补丁件.json>",
		`[{"old":"整行原文","new":"新行"}]`,
		"恰好命中 1 次",
		"--dry-run",
		"退码 2 必须读判词再换门",
	} {
		if !strings.Contains(p, kw) {
			t.Errorf("系统提示缺写面要件 %q", kw)
		}
	}

	// ③ 硬断言：不许留含糊话（「可能可以」= 蛋照样不试 ⇒ 等于没写）
	for _, v := range eggVaguePhrases {
		if strings.Contains(p, v) {
			t.Errorf("写面段出现含糊词 %q —— 必须明确「能写」或明确点名限制", v)
		}
	}

	// ④ 写面段 ≤7 行（常驻提示不膨胀；宪法段另有 ≤15 行总闸）
	//
	// 2026-11-07 由 6 → 7：新增一条「参数带 JSON/引号时首选 argv 直传」——
	// 实测模型在 command 串里套 JSON 被 shell 吃掉引号，重试 8 次；argv 形态能把这类事故归零。
	// 总宪法仍 13 行（≤15），未突破真正的膨胀闸。
	i := strings.Index(p, "# 写面")
	if i < 0 {
		t.Fatalf("系统提示没有「# 写面」段")
	}
	sec := p[i:]
	var lines int
	for _, ln := range strings.Split(strings.TrimRight(sec, "\n"), "\n") {
		if strings.TrimSpace(ln) != "" {
			lines++
		}
	}
	if lines > 7 {
		t.Fatalf("写面段 %d 行（上限 7）", lines)
	}
	t.Logf("【写面段全文 · %d 行】\n%s", lines, sec)
}
