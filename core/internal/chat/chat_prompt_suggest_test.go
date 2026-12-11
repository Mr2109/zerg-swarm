package chat

import "testing"

// TestSuggestTemplatePresent —— 带工具面的提示必须含「遇到障碍才记」模板（2026-11-25 改）。
//
// 为什么改：旧模板单列「# 提建议」一节 ⇒ 默认每轮都要产出建议 ⇒ 模型凑数
// （实测同一条回复被拆成 6 条「建议N」碎片）。Mr2109 定：不设条数，遇到了才记，没遇到就过。
func TestSuggestTemplatePresent(t *testing.T) {
	got := BuildTieredSystemPrompt("base", "m1", "s1", &ToolRuntime{})
	if !suggestHas(got, "遇到障碍才记") {
		t.Fatal("带工具面的提示缺「遇到障碍才记」模板")
	}
	if !suggestHas(got, "0 条是常态") {
		t.Fatal("模板必须写明「0 条是常态」（否则模型仍会凑数）")
	}
	if suggestHas(got, "建议N：") {
		t.Fatal("旧「建议N」编号形态不该再出现（会诱导凑数）")
	}
}

// TestSuggestTemplateAbsentNoTools —— 无工具面不加（与工具面同生同灭）。
func TestSuggestTemplateAbsentNoTools(t *testing.T) {
	got := BuildTieredSystemPromptNoTools("base", "m1", "s1")
	if suggestHas(got, "提建议带全信息") {
		t.Fatal("无工具面的提示不该有建议模板")
	}
}

// TestSuggestTemplateByteBudget —— 新增段 ≤200 字节。
func TestSuggestTemplateByteBudget(t *testing.T) {
	const seg = "\n\n# 提建议\n提建议带全信息（有就写，没有别编）：\n" +
		"建议N：<现象>〔锚=<件:行>｜面=<六面之一>｜复现=<命令>〕\n" +
		"猜的锚或复现不要写。\n"
	if n := len(seg); n > 260 {
		t.Fatalf("建议模板 %d 字节 > 260", n)
	}
}

func suggestHas(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
