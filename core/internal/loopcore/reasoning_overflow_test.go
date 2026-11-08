package loopcore

// reasoning_overflow_test.go —— 「思考溢进正文」标（2026-11-08 · Mr2109 拍板按 B）
//
// 判据刻意保守：英文自语标记 ≥5 处 且（finish=length 或 正文 ≥4000 字符）。
// 三个负控比正控更重要——误标会让正常交付被当成废稿。

import (
	"strings"
	"testing"
)

const sampleSelfTalk = `So the machine IS edge-node in the request body. Let me think about it.
Wait, the unload request correctly targets edge-node. Hmm, but the post-read says Mr2109.
Actually, the post-read reads by model name. I should check that path.
Let me think again: the API returns one host per model name. So I need to verify.
Okay, that explains it. But I never made any actual changes — 0 write success.
I need to be careful here. Let's look at the code once more.
`

func TestLooksLikeReasoningOverflowHitsRealCase(t *testing.T) {
	if !LooksLikeReasoningOverflow(sampleSelfTalk, "length") {
		t.Fatal("真实病象样本应命中（英文自语 + finish=length）")
	}
	long := strings.Repeat(sampleSelfTalk, 12) // > 4000 字符（真实病象 11,363 字）
	if !LooksLikeReasoningOverflow(long, "stop") {
		t.Fatal("超长自语即便 finish=stop 也该命中（≥4000 字符）")
	}
}

func TestLooksLikeReasoningOverflowSparesNormalAnswers(t *testing.T) {
	// 负控①：正常中文交付（夹一句带引号的英文），不得命中
	zh := "结论：卸载请求路由正确（请求体 machine=edge-node）；那句 Mr2109 来自后置读数按模型名读取。" +
		"证据：family_eggs_cocoons.go:1457-1460 与 :1634-1638。修法已落在 4b589452c。"
	if LooksLikeReasoningOverflow(zh, "stop") {
		t.Fatal("正常中文交付被误标")
	}
	// 负控②：短英文回答里恰好有一句 Let me —— 标记不足 5 处
	short := "Let me check the code first. The route is correct."
	if LooksLikeReasoningOverflow(short, "stop") {
		t.Fatal("短英文回答（1 句自语）被误标")
	}
	// 负控③：空正文
	if LooksLikeReasoningOverflow("", "length") {
		t.Fatal("空正文不该走到这枚标（截断另有 TruncationOnlyNote）")
	}
}

func TestAppendReasoningOverflowNoteIsIdempotent(t *testing.T) {
	once := AppendReasoningOverflowNote(sampleSelfTalk)
	if !strings.Contains(once, ReasoningOverflowMark) {
		t.Fatal("应追加标")
	}
	if !strings.HasPrefix(once, "So the machine IS edge-node") {
		t.Fatal("原文必须一字不动地保留在最前（✗ 不许改写正文）")
	}
	twice := AppendReasoningOverflowNote(once)
	if strings.Count(twice, ReasoningOverflowMark) != 1 {
		t.Fatalf("同一枚标不许叠两遍：%d", strings.Count(twice, ReasoningOverflowMark))
	}
}
