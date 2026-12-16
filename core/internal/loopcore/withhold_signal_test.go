package loopcore

import (
	"context"
	"strings"
	"testing"
)

// 确定性证明：撞上 no_progress 收尾时，**最后一发真的拿到了撤工具信号**。
//
// 为什么要这个用例：真实模型撞不到阈值（实测 4 轮就 natural 收工），
// 而「撤工具」以前传 nil —— 对话模式 nil 无差别（工具在系统提示面）⇒ 撤不掉。
// 这里用脚本化假引擎反复同工具同参数，把 progressGate 逼到 stalled，逐发记录 tools 参数。
func TestNoProgressFinalRoundSendsWithholdSignal(t *testing.T) {
	const rounds = 40
	script := make([]Response, rounds)
	for i := 0; i < rounds; i++ {
		// 同工具、同参数 ⇒ 每一轮都不产生新事实 ⇒ 计入空转
		script[i] = toolRound("c1", "read", "path", "same.txt")
	}
	var seen [][]map[string]any
	base := scriptedInfer(script, nil)
	infer := func(ctx context.Context, model, sysPrompt string, msgs []map[string]any,
		onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
		cp := append([]map[string]any(nil), tools...)
		seen = append(seen, cp)
		return base(ctx, model, sysPrompt, msgs, onDelta, tools)
	}
	exec := func(ctx context.Context, name string, args map[string]any) (string, string, error) {
		return "ok", "1ms", nil
	}
	res := Run(context.Background(), Config{MaxRounds: 0}, "m1", "sys", nil,
		Deps{Infer: infer, Exec: exec, Session: "sess-wh"})
	// 实测：同工具同参数时 **loopguard_escalate 先于 no_progress 触发**（第 5 轮）
	// ⇒ 本用例改为刻画真实终局，并检查收尾那一发到底有没有撤工具。
	t.Logf("终局=%s 轮数=%d 末发工具=%v", res.ExitKind, len(seen), seen[len(seen)-1])
	if res.ExitKind != "no_progress" && res.ExitKind != "loopguard_escalate" {
		t.Fatalf("意外的终局 %q", res.ExitKind)
	}
	if len(seen) < 2 {
		t.Fatalf("至少两发才算得上收尾轮：%d", len(seen))
	}
	last := seen[len(seen)-1]
	// 实测刻画：loopguard_escalate 的收尾那一发**工具面为空**（[]，不是 nil）。
	// ⚠ 待定缺口：这条路径也没发撤工具信号 —— 对话模式下"空"同样撤不掉（工具在提示面）。
	// 2026-11-12：loopguard 收尾发也发撤工具信号（与 no_progress 对齐）
	if len(last) != 1 {
		t.Fatalf("收尾那一发必须**只带一件**：显式撤工具信号，实得 %d 件：%v", len(last), last)
	}
	if v, ok := last[0]["__no_tools__"].(bool); !ok || !v {
		t.Fatalf("收尾那一发必须是撤工具信号 __no_tools__=true，实得 %v", last)
	}
	// 空转之前的轮次不得携带该信号（否则等于全程无工具）
	for i, tl := range seen[:len(seen)-1] {
		for _, m := range tl {
			if v, ok := m["__no_tools__"].(bool); ok && v {
				t.Fatalf("第 %d 发被误撤工具：%v", i+1, tl)
			}
		}
	}
	if res.ExitReason == "" {
		t.Fatalf("收尾必须交代真因（否则模型只能猜）")
	}
}

// 收尾轮 ExitReason 必带 no_progress 并交代「已撤工具」—— 模型得知道为什么最后一发没工具。
func TestNoProgressExitReasonAnnouncesWithhold(t *testing.T) {
	const rounds = 40
	script := make([]Response, rounds)
	for i := 0; i < rounds; i++ {
		script[i] = toolRound("c1", "read", "path", "same.txt")
	}
	base := scriptedInfer(script, nil)
	infer := func(ctx context.Context, model, sysPrompt string, msgs []map[string]any,
		onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
		return base(ctx, model, sysPrompt, msgs, onDelta, tools)
	}
	exec := func(ctx context.Context, name string, args map[string]any) (string, string, error) {
		return "ok", "1ms", nil
	}
	res := Run(context.Background(), Config{MaxRounds: 0}, "m1", "sys", nil,
		Deps{Infer: infer, Exec: exec, Session: "sess-rr"})
	if res.ExitKind != "no_progress" && res.ExitKind != "loopguard_escalate" {
		t.Fatalf("期望 no_progress/loopguard 收尾，实得 %q", res.ExitKind)
	}
	if !strings.Contains(res.ExitReason, "收尾轮已撤工具") {
		t.Fatalf("ExitReason 须交代收尾轮已撤工具，实得 %q", res.ExitReason)
	}
	if !strings.Contains(res.ExitReason, "no_progress") && !strings.Contains(res.ExitReason, "指纹守卫") {
		t.Fatalf("ExitReason 须交代判据（no_progress 或 loopguard），实得 %q", res.ExitReason)
	}
}
