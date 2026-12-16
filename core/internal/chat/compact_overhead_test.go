package chat

// compact_overhead_test.go — #02 判据：压缩阈值扣固定开销时，
// 调用方没交 sysPrompt 必须回落「会话冻结的系统提示」，不能只扣工具定义那一半。
//
// 实测依据：system 占 5,168 token（chat_obs prompt 分段），32K 窗口的 16%。
// 现状：非流式路径在压缩点之后才组装 sysPrompt，旧实现只交工具定义 ⇒ 阈值判晚。

import (
	"strings"
	"testing"
)

func TestCompactOverhead_FallsBackToFrozenPrompt(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("ornith-1.5-35b", "desktop", "", "阈值扣开销")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	const frozen = "SYSTEM-FROZEN-5K-TOKENS"
	if err := st.saveFrozenPrompt(se.ID, frozen, "ornith-1.5-35b"); err != nil {
		t.Fatalf("冻结提示失败: %v", err)
	}

	// ① 调用方只交工具定义 ⇒ 回落冻结的系统提示
	sys, tools := st.resolveCompactOverheadFor(se.ID, []CompactOption{WithFixedOverhead("", `[{"x":1}]`)})
	if strings.TrimSpace(sys) != frozen {
		t.Fatalf("未交 sysPrompt 时应回落会话冻结提示，实得 %q", sys)
	}
	if tools != `[{"x":1}]` {
		t.Fatalf("工具定义不应被丢弃，实得 %q", tools)
	}

	// ② 调用方交了就优先用它（不被冻结值覆盖）
	sys2, _ := st.resolveCompactOverheadFor(se.ID, []CompactOption{WithFixedOverhead("CALLER-SYS", "")})
	if sys2 != "CALLER-SYS" {
		t.Fatalf("调用方给了 sysPrompt 时应原样使用，实得 %q", sys2)
	}

	// ③ 会话未冻结 ⇒ 保持空（回落旧口径，不臆造）
	se2, err := st.CreateSession("ornith-1.5-35b", "desktop", "", "无冻结")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	if sys3, _ := st.resolveCompactOverheadFor(se2.ID, nil); sys3 != "" {
		t.Fatalf("无冻结提示时应保持空，实得 %q", sys3)
	}

	// ④ 对照：旧口径（无回落）拿到的就是空串 —— 本层修的是真差异
	if oldSys, _ := resolveCompactOverhead([]CompactOption{WithFixedOverhead("", `[]`)}); oldSys != "" {
		t.Fatalf("旧口径应返回空串，实得 %q", oldSys)
	}
}
