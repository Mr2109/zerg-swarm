// compact_prune_test.go —— ★ 2026-11-01（GAP-20261101-04）三条判据：
//
//	甲 pruneToolsByBudget：工具结果按**字节预算**保留，不再「只留最近 3 条」；
//	乙 toolPrunedPlaceholder：清理后留「首行 + 重取指引」，不是一句空占位；
//	丙 injectPreCompactNotice：上下文用到阈值 80% 时插一次性提示（幂等）。
package chatlog

import (
	"strings"
	"testing"
)

func mkToolMsg(content string) Message {
	return Message{Role: "tool", Kind: KindToolResult, Content: content}
}

func TestPruneToolsByBudget(t *testing.T) {
	// 10 条 × 10KB，预算 48KB ⇒ 至少保留最近 4 条；更旧的被替为摘要占位。
	msgs := make([]Message, 0, 10)
	for i := 0; i < 10; i++ {
		msgs = append(msgs, mkToolMsg(strings.Repeat("x", 10*1024)))
	}
	n := pruneToolsByBudget(msgs, 48*1024)
	if n == 0 {
		t.Fatalf("应当发生清理，实际 0 条")
	}
	kept := 0
	for _, m := range msgs {
		if !strings.HasPrefix(m.Content, PrunedToolResultPlaceholder) {
			kept++
		}
	}
	if kept < 4 {
		t.Fatalf("预算 48KB 应至少保留 4 条，实际 %d 条", kept)
	}
	// 乙：占位必须带线索
	if !strings.Contains(msgs[0].Content, "首行") || !strings.Contains(msgs[0].Content, "重取") {
		t.Fatalf("占位缺线索: %q", msgs[0].Content)
	}
	// 幂等：再跑一次不应再改
	if n2 := pruneToolsByBudget(msgs, 48*1024); n2 != 0 {
		t.Fatalf("第二次不该再清理，实际 %d", n2)
	}
}

func TestInjectPreCompactNotice(t *testing.T) {
	msgs := []Message{{Role: "user", Kind: KindMessage, Content: "hi"}}
	// 未到 80% ⇒ 不插
	if out, n := injectPreCompactNotice(msgs, 100, 1000); n != 0 || len(out) != 1 {
		t.Fatalf("未到阈值不该插：n=%d len=%d", n, len(out))
	}
	// 到 80% ⇒ 插一条，且插在末尾消息之前
	out, n := injectPreCompactNotice(msgs, 800, 1000)
	if n != 1 || len(out) != 2 {
		t.Fatalf("应插一条：n=%d len=%d", n, len(out))
	}
	if !strings.HasPrefix(out[0].Content, PreCompactNoticeMarker) {
		t.Fatalf("插入位置或内容不对: %q", out[0].Content)
	}
	// 幂等
	if out2, n2 := injectPreCompactNotice(out, 900, 1000); n2 != 0 || len(out2) != 2 {
		t.Fatalf("重复插入：n=%d len=%d", n2, len(out2))
	}
}
