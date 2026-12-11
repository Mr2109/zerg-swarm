package chat

// gate_wallclock_test.go —— 墙钟口径。
//
// ★ 2026-12-08 Mr2109 拍板「放开预算 · 不要墙钟」：`WallClockFor` 一律返回 **0（不限）**。
//   旧口径（2026-11-05：普通 30 分钟 · 思考型 1 小时）作废 —— 实测长活到第 19 轮仍被截。
//   0 的语义在 loopcore 已就绪：`cfg.WallClock == 0` ⇒ 不硬掐、`remaining_s` 播 -1、时间预算闸不启用。
//   兜底仍有 `MaxToolRounds`（轮数上限）。
//
// 本件钉的是：① 现在必须为 0；② 一旦有人把它改回正数，必须 ≥ 单轮限时（否则闸还没到就被掐）。

import (
	"testing"
	"time"
)

func TestWallClockIsUnlimited(t *testing.T) {
	for _, m := range []string{"", "unknown-model", "llama-3-8b", "Qwen3.8-27B", "ornith-1.5-35b", "deepseek-v3"} {
		if got := WallClockFor(m); got != 0 {
			t.Errorf("%q：2026-12-08 起墙钟应为 0（不限），实得 %s", m, got)
		}
	}
}

// 反向守卫：若将来恢复有限墙钟，**必须 ≥ 单轮限时**（0 视为 ∞，平凡满足）。
func TestWallClockNeverBelowRoundTimeout(t *testing.T) {
	for _, m := range []string{"ornith-1.5-35b", "Qwen3.8-27B", "deepseek-v3", "K2-Horizon-MoVA-36B", "nemotron-4"} {
		w, rt := WallClockFor(m), RoundTimeoutFor(m)
		if w > 0 && w < rt {
			t.Errorf("%s：墙钟 %s < 单轮限时 %s（闸还没到就被掐）", m, w, rt)
		}
	}
}

// 单轮限时本身仍必须是正数（0 墙钟不等于没有单轮上限）。
func TestRoundTimeoutStillPositive(t *testing.T) {
	for _, m := range []string{"ornith-1.5-35b", "Qwen3.8-27B", "llama-3-8b"} {
		if rt := RoundTimeoutFor(m); rt <= 0 {
			t.Errorf("%s：单轮限时必须为正，实得 %s", m, rt)
		}
	}
}

var _ = time.Second
