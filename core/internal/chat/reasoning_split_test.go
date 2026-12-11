package chat

import (
	"strings"
	"testing"
)

// 事故背景：历史 assistant 只带 content（思考混在里面）、不带 reasoning_content
// ⇒ Qwen3 官方模板整段当正文 ⇒ 模型照抄口吻 ⇒ 正文污染。以下用例守住"分开"这条铁律。
func TestSplitReasoningPairsAndUnclosed(t *testing.T) {
	cases := []struct {
		name        string
		content     string
		wantReason  string
		wantContent string
	}{
		{"成对标签", "<think>我在想</think>这是正文", "我在想", "这是正文"},
		{"未闭合在开头", "<think>还在想…这是正文", "还在想…这是正文", ""},
		{"中段字面标签不吃后文", "正文说 <think> 是个标签，后面还有字", "", "正文说 <think> 是个标签，后面还有字"},
		{"无标签", "只有正文", "", "只有正文"},
	}
	for _, c := range cases {
		gotR, gotC := splitReasoning(c.content)
		if gotR != c.wantReason || gotC != c.wantContent {
			t.Errorf("[%s] 得到（%q, %q）期望（%q, %q）", c.name, gotR, gotC, c.wantReason, c.wantContent)
		}
	}
}

func TestSplitReasoningForHistoryKeepsThemSeparate(t *testing.T) {
	// 库里已分栏 ⇒ 原样分开（正文不得含思考）
	r, c := SplitReasoningForHistory("这是正文", "我在想")
	if r != "我在想" || c != "这是正文" {
		t.Fatalf("分栏历史被破坏：（%q, %q）", r, c)
	}
	// 历史脏数据：思考被同时写进 content 前缀 ⇒ 必须剥掉，正文干净
	r2, c2 := SplitReasoningForHistory("我在想这是正文", "我在想")
	if r2 != "我在想" || c2 != "这是正文" {
		t.Fatalf("脏数据前缀未剥净：（%q, %q）", r2, c2)
	}
}

// TestSplitReasoningChannelMarkers —— 2026-10-24（对话面缺陷）：Nemotron 在带 tools 的路径下
// 把思考写进正文，用的是全角 channel 标记 `<｜thinking｜>…<｜end▁of▁thinking｜>`（U+FF5C / U+2581）。
// 旧实现只认 ASCII `<think>` ⇒ 思考原样留在 content、reasoning 恒空（实测 `chat show` 可见）。
func TestSplitReasoningChannelMarkers(t *testing.T) {
	cases := []struct {
		name        string
		content     string
		wantReason  string
		wantContent string
	}{
		{"全角 thinking", "<\uff5cthinking\uff5c>我在想<\uff5cend\u2581of\u2581thinking\uff5c>这是正文", "我在想", "这是正文"},
		{"全角 think", "<\uff5cthink\uff5c>在想<\uff5cend\u2581of\u2581think\uff5c>正文", "在想", "正文"},
		{"半角 channel", "<|thinking|>在想<|/thinking|>正文", "在想", "正文"},
		{"全角斜杠闭合", "<\uff5cthinking\uff5c>在想<\uff5c/thinking\uff5c>正文", "在想", "正文"},
	}
	for _, c := range cases {
		gotR, gotC := splitReasoning(c.content)
		if gotR != c.wantReason || gotC != c.wantContent {
			t.Errorf("[%s] 得到（%q, %q）期望（%q, %q）", c.name, gotR, gotC, c.wantReason, c.wantContent)
		}
	}
}

// ── 压缩·01：坏格式轮痕迹（发送面剥除 · chat 包纯函数面）──────────────────────────
//
// 四组用例对应任务验收：
//
//	① 残缺 `<tool_call` 的轮 ⇒ 剥干净且带标记（夹具是 chat.db 里的真样，逐字抄下来）
//	② 存储面原文不变 —— 本函数不落库；api 层另有 `historyMsg` 的对照用例
//	③ 正常轮零回归 —— 正文、合法 XML 块、合法 JSON 块、空正文一个字节都不动、不加标记
//	④ 连续两轮坏格式不叠加 —— 同一段连剥两遍等值、标记只出现一次；一段里两处残片也只落一行

// 真样 1（chat.db · id 3281 · chat_20261104_203855_976a26）：
// `<tool_call><function=zerg><parameter=command>` 的参数没闭合，值一路拖到执行回执。
const badFmtSampleUnclosedParam = "<tool_call>\n<function=zerg>\n<parameter=command>zerg fs write core/cmd/zerg/family_registry_sync_test.go --replace /Users/ms01/.hermes/cache/scratch/zerg-keyset/registry.patch.json --by\n[EXEC 句柄 x-8418868d] / 已写 core/cmd/zerg/family_registry_sync_test.go · 7282 字节 · rc=0"

// 真样 2（chat.db · id 3040 · chat_20261104_160614_87665d）：
// 半截 JSON `<tool_call>\n{"<thinking>"}` 夹在正文中间，前后都是正当正文。
const badFmtSampleMidJSON = "Let me look at the afmCheckMap function and how it reads the schema and files.\n<tool_call>\n{\"<thinking>\"}\nLet me read afmCheckMap at 1386-1470 to understand how it reads the schema field.\n\n【降级完成】 已完成的步 > 0 ⇒ 降级。"

// 真样 3（chat.db · id 2274 · chat_20261102_114719_7d95e5）：
// `<invoke>` 形态残片（`</invoke>` 有、`</tool_call>` 没有），尾巴上跟着收尾说明。
const badFmtSampleInvoke = "<tool_call>\n<invoke name=\"zerg\">\n<parameter name=\"command\">zerg code show core/cmd/zerg/cmdtable_chat.go:96-102</parameter>\n</invoke>\n\n【已升级给人】 零进展或无可继续路径 ⇒ 升级给人（退出原因：bad_format）"

// ① 残缺 `<tool_call` 的轮 ⇒ 剥干净且落一行标记。
func TestStripBadFormatTraceUnclosedToolCall(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantHas string // 残留正文里应保住的那一句（空串 = 整段都是残片，只要标记）
	}{
		{"参数没闭合", badFmtSampleUnclosedParam, ""},
		{"半截JSON夹在正文中间", badFmtSampleMidJSON, "Let me read afmCheckMap at 1386-1470"},
		{"invoke形态残片", badFmtSampleInvoke, "【已升级给人】"},
	}
	for _, c := range cases {
		got, stripped := StripBadFormatTrace(c.content)
		if !stripped {
			t.Fatalf("%s：没判出坏格式痕迹（原样返回）", c.name)
		}
		for _, bad := range []string{"<tool_call", "<function=", "<parameter", "<invoke"} {
			if strings.Contains(got, bad) {
				t.Fatalf("%s：发送面仍带残片 %q ⇒ %q", c.name, bad, got)
			}
		}
		if !strings.Contains(got, BadFormatStripNote) {
			t.Fatalf("%s：缺标记行 ⇒ %q", c.name, got)
		}
		if c.wantHas != "" && !strings.Contains(got, c.wantHas) {
			t.Fatalf("%s：连正当正文一起剪掉了（丢了 %q）⇒ %q", c.name, c.wantHas, got)
		}
		if strings.Count(got, BadFormatStripNote) != 1 {
			t.Fatalf("%s：标记不止一行 ⇒ %q", c.name, got)
		}
	}
}

// ①-续 重复前缀：连吐 45 个 `<tool_call>`（真样 id 3249）⇒ 压成零个，正文「新会话」留住。
func TestStripBadFormatTraceRepeatedPrefix(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 45; i++ {
		b.WriteString("<tool_call>\n")
	}
	b.WriteString("\n新会话")
	got, stripped := StripBadFormatTrace(b.String())
	if !stripped {
		t.Fatal("连吐 45 个 <tool_call> 没被判成坏格式")
	}
	if strings.Contains(got, "<tool_call") {
		t.Fatalf("重复前缀没剥干净 ⇒ %q", got)
	}
	if !strings.Contains(got, "新会话") {
		t.Fatalf("把正文「新会话」一起剪了 ⇒ %q", got)
	}
	if strings.Count(got, BadFormatStripNote) != 1 {
		t.Fatalf("标记不止一行 ⇒ %q", got)
	}
}

// ③ 正常轮零回归：一个字节都不动、不加标记、返回 stripped=false。
func TestStripBadFormatTraceNormalTurnsUntouched(t *testing.T) {
	cases := []struct{ name, content string }{
		{"纯正文", "已核过三件，build rc=0。"},
		{"合法XML块", "先看文件。\n<tool_call>\n<function=zerg>\n<parameter=command>zerg code show core/x.go:1-9</parameter>\n</function>\n</tool_call>\n\n结论如上。"},
		{"合法JSON块", "<tool_call>{\"name\":\"zerg\",\"arguments\":{\"command\":\"zerg help\"}}</tool_call>"},
		{"空正文", ""},
		{"只有空白", "  \n\t "},
		{"提到标签但不残缺", "上次那轮写的是 `<tool_call>` 开标签，没闭合。"},
	}
	for _, c := range cases {
		got, stripped := StripBadFormatTrace(c.content)
		if stripped {
			t.Fatalf("%s：正常轮被判成坏格式 ⇒ %q", c.name, got)
		}
		if got != c.content {
			t.Fatalf("%s：正常轮被改动 ⇒ 前 %q / 后 %q", c.name, c.content, got)
		}
	}
}

// ④ 连续两轮坏格式不叠加：连剥两遍等值、标记恒一行；一段里两处残片也只落一行标记。
func TestStripBadFormatTraceIdempotent(t *testing.T) {
	first, stripped := StripBadFormatTrace(badFmtSampleMidJSON)
	if !stripped {
		t.Fatal("首轮没判出坏格式")
	}
	second, again := StripBadFormatTrace(first)
	if again || second != first {
		t.Fatalf("第二轮又剥了一次（叠加）⇒ 首轮 %q / 二轮 %q", first, second)
	}
	if strings.Count(second, BadFormatStripNote) != 1 {
		t.Fatalf("标记叠成多行 ⇒ %q", second)
	}

	twoFrags := "前一段正文。\n" + badFmtSampleUnclosedParam + "\n\n后一段正文。\n" + badFmtSampleInvoke
	got, stripped := StripBadFormatTrace(twoFrags)
	if !stripped {
		t.Fatal("一段里两处残片没判出坏格式")
	}
	if strings.Count(got, BadFormatStripNote) != 1 {
		t.Fatalf("两处残片各落一行标记（叠加）⇒ %q", got)
	}
	if strings.Contains(got, "<tool_call") || strings.Contains(got, "<invoke") {
		t.Fatalf("两处残片没剥干净 ⇒ %q", got)
	}
}
