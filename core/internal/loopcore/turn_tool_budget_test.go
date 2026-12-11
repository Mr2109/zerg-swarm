package loopcore

import (
	"fmt"
	"strings"
	"testing"
)

// 整轮工具回执预算（2026-11-27 · 对话空转治本）的判据。
//
// 病：单次回执有限额、累计没有 —— 实测一路 33 轮 × ~9.5K 字符把上下文与输出额度一起吃光，
// 模型只剩思辨自语、finish=length、零交付。下面三条钉住「刹车真在」：
//
//	① 片段化只留 turnToolHardClipChars 个字符（多一个都不留）
//	② 提示里必须点名「已用 X / Y」—— 否则模型不知道自己为什么只拿到片段
//	③ 预算常量必须满足 0 < 硬裁 ≤ 整轮（否则等于常开或常关，两种都是病）
func TestClipByTurnBudgetTrimsToHardClip(t *testing.T) {
	long := strings.Repeat("字", turnToolHardClipChars*3)
	got := clipByTurnBudget(long, turnToolBudgetChars+12345)

	head := strings.SplitN(got, "\n", 2)
	if len(head) < 2 {
		t.Fatalf("片段应有一行提示 + 正文，实得 %q", got)
	}
	body := strings.SplitN(head[1], "\n…（其余略）", 2)[0]
	if n := len([]rune(body)); n != turnToolHardClipChars {
		t.Fatalf("正文应恰好留 %d 字符，实得 %d", turnToolHardClipChars, n)
	}
	if !strings.Contains(head[0], "整轮工具回执已用") {
		t.Fatalf("提示行必须点名整轮预算：%q", head[0])
	}
	if !strings.Contains(head[0], fmt.Sprintf("%d", turnToolBudgetChars)) {
		t.Fatalf("提示行必须带上限 %d：%q", turnToolBudgetChars, head[0])
	}
}

func TestClipByTurnBudgetKeepsShortBodyIntact(t *testing.T) {
	short := "rc=0 ok"
	got := clipByTurnBudget(short, turnToolBudgetChars+1)
	if !strings.Contains(got, short) {
		t.Fatalf("短回执必须原样保留：%q", got)
	}
}

func TestTurnBudgetConstantsSane(t *testing.T) {
	if turnToolBudgetChars <= 0 || turnToolHardClipChars <= 0 {
		t.Fatalf("预算与硬裁都必须为正：%d / %d", turnToolBudgetChars, turnToolHardClipChars)
	}
	if turnToolHardClipChars > turnToolBudgetChars {
		t.Fatalf("硬裁不许大于整轮预算（等于常关）：%d > %d", turnToolHardClipChars, turnToolBudgetChars)
	}
	if turnBudgetNudgeMsg == "" || !strings.Contains(turnBudgetNudgeMsg, "收口") {
		t.Fatalf("收口提示必须存在且点名「收口」：%q", turnBudgetNudgeMsg)
	}
}
