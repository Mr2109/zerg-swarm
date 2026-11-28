package loopcore

import (
	"strings"
	"testing"
)

// TestForcedTextOnly_ReasoningFallback —— GAP-20261128-01 的核心判据。
//
// 症状：思考型模型（example-35b-v2/qwen3.8/k2）常见「正文空、思考区有结论」，
// 旧函数只看 Content ⇒ 收尾轮交付变空。
func TestForcedTextOnly_ReasoningFallback(t *testing.T) {
	got := forcedTextOnlyContentWithReasoning("", "", "结论：三条测试全绿，无需改动。")
	if !strings.Contains(got, "结论：三条测试全绿") {
		t.Fatalf("两个正文都空时该取 Reasoning，实际：%q", got)
	}
}

// TestForcedTextOnly_ClosingWins —— 补轮正文优先级最高（不许被 reasoning 抢）。
func TestForcedTextOnly_ClosingWins(t *testing.T) {
	got := forcedTextOnlyContentWithReasoning("补轮正文", "本轮正文", "思考内容")
	if got != "补轮正文" {
		t.Fatalf("补轮正文应最优先，实际：%q", got)
	}
}

// TestForcedTextOnly_CarryBeatsReasoning —— 本轮正文次之，仍压过 reasoning。
func TestForcedTextOnly_CarryBeatsReasoning(t *testing.T) {
	got := forcedTextOnlyContentWithReasoning("", "本轮正文", "思考内容")
	if got != "本轮正文" {
		t.Fatalf("本轮正文应压过 reasoning，实际：%q", got)
	}
}

// TestForcedTextOnly_AllEmpty —— 三档都空 ⇒ 如实说明（不许编造结论）。
func TestForcedTextOnly_AllEmpty(t *testing.T) {
	got := forcedTextOnlyContentWithReasoning("", "", "")
	if got != forcedTextOnlyEmptyNote {
		t.Fatalf("三档都空应返回如实说明，实际：%q", got)
	}
	if !strings.Contains(got, "没有给出结论") {
		t.Errorf("如实说明应讲清「没有结论」，实际：%q", got)
	}
}

// TestForcedTextOnly_WhitespaceOnly —— 纯空白的 reasoning 不算内容（不许把空格当交付）。
func TestForcedTextOnly_WhitespaceOnly(t *testing.T) {
	got := forcedTextOnlyContentWithReasoning("", "", "   \n\t  ")
	if got != forcedTextOnlyEmptyNote {
		t.Fatalf("纯空白 reasoning 应被当成空，实际：%q", got)
	}
}

// TestForcedTextOnly_LegacyUnchanged —— 旧两参数函数行为不变（既有单测与调用点不受影响）。
func TestForcedTextOnly_LegacyUnchanged(t *testing.T) {
	if got := forcedTextOnlyContent("补轮", "本轮"); got != "补轮" {
		t.Errorf("旧函数优先级不变：实得 %q", got)
	}
	if got := forcedTextOnlyContent("", "本轮"); got != "本轮" {
		t.Errorf("旧函数优先级不变：实得 %q", got)
	}
	if got := forcedTextOnlyContent("", ""); got != forcedTextOnlyEmptyNote {
		t.Errorf("旧函数兜底不变：实得 %q", got)
	}
}
