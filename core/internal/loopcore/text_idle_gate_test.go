package loopcore

// text_idle_gate_test.go —— GAP-20261209-12 的判据。
//
// 病：ObserveRound 的键是「工具名+参数原文」，纯思考轮（keys 空）不计空转 ⇒
// 模型整轮只吐长正文、不调工具时一路空转到墙钟（实测 64 轮 / 127 次调用 / 零交付）。
// 治法：按**正文相似度**记空转；只认相似不认篇幅，正常写长文（每轮内容在变）不误伤。

import (
	"strings"
	"testing"
)

func longBody(seed string) string {
	// >200 字，且不同 seed 之间差异明显（Jaccard 会低）
	return strings.Repeat(seed, 60)
}

func TestTextIdleGateTripsOnRepeatedBody(t *testing.T) {
	g := &textIdleGate{}
	body := longBody("这是一段反复复述同一个结论的长正文，没有任何工具调用，也没有写盘动作。")
	var hit bool
	for i := 0; i < textIdleRepeatLimit; i++ {
		hit = g.Observe(body, 0, 0)
	}
	if !hit {
		t.Fatalf("连续 %d 轮相同长文应判停滞，实得 false", textIdleRepeatLimit)
	}
}

func TestTextIdleGateSilentOnVaryingBody(t *testing.T) {
	g := &textIdleGate{}
	seeds := []string{"第一段讲的是甲方案的前提与边界。", "第二段换成了乙方案的成本与回收。", "第三段讨论丙方案的风险与退路。", "第四段补充丁方案的排期与依赖。", "第五段回到甲方案收口。"}
	for i, s := range seeds {
		if g.Observe(longBody(s), 0, 0) {
			t.Fatalf("第 %d 轮正文不同，不应判停滞", i+1)
		}
	}
}

func TestTextIdleGateResetsOnToolCalls(t *testing.T) {
	g := &textIdleGate{}
	body := longBody("同一段长正文反复出现，但中间夹了一次工具调用。")
	for i := 0; i < textIdleRepeatLimit-1; i++ {
		g.Observe(body, 0, 0)
	}
	// 有工具 ⇒ 清零
	if g.Observe(body, 1, 0) {
		t.Fatal("有工具调用的一轮不应判停滞")
	}
	if g.Observe(body, 0, 0) {
		t.Fatal("清零后第一轮相同正文不应立刻判停滞")
	}
}

func TestTextIdleGateIgnoresShortBody(t *testing.T) {
	g := &textIdleGate{}
	short := "好的，我继续。"
	for i := 0; i < textIdleRepeatLimit*3; i++ {
		if g.Observe(short, 0, 0) {
			t.Fatal("短正文（<200 字）不参与判停滞")
		}
	}
}
