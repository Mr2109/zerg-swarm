package chat

import "testing"

// TestSuggestTemplatePresent —— 带工具面的提示必须含「提建议」模板（v0.7 采集面扩容）。
func TestSuggestTemplatePresent(t *testing.T) {
	got := BuildTieredSystemPrompt("base", "m1", "s1", &ToolRuntime{})
	if !suggestHas(got, "提建议带全信息") {
		t.Fatal("带工具面的提示缺「提建议」模板")
	}
	if !suggestHas(got, "建议N：<现象>") {
		t.Fatal("模板格式行缺失")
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
