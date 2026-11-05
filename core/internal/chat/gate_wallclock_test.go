package chat

// gate_wallclock_test.go —— 墙钟口径（Mr2109 2026-11-05 定：普通 30 分钟 · 思考型 1 小时）。
//
// 为什么要有：墙钟写死过 600s，库内自清洁活跑到 623s 被截、只落检查点一行没交。
// 判据四格：普通模型 30m / 思考型 60m / 始终 ≥ 单轮限时 / 不得为 0 或负。

import (
	"testing"
	"time"
)

func TestWallClockForOrdinaryModel(t *testing.T) {
	// 非思考型的普通模型：30m（thinkingFloorSec 表外）
	if got := WallClockFor("llama-3-8b"); got != 30*time.Minute {
		t.Fatalf("普通模型墙钟应为 30m，实得 %s", got)
	}
}

// example-35b-v2 / example-moe-36b 与 qwen3.8 一样是思考型（三份适配器都带 --reasoning-budget）⇒ 必须 1h。
func TestWallClockForOrnithIsThinking(t *testing.T) {
	for _, m := range []string{"example-35b-v2", "example-moe-36b", "Nemotron-3.5-Super-VL-120B-A12B", "deepseek-v3"} {
		if got := WallClockFor(m); got != 60*time.Minute {
			t.Errorf("%s 属思考型，墙钟应为 60m，实得 %s", m, got)
		}
	}
}

func TestWallClockForThinkingModel(t *testing.T) {
	if got := WallClockFor("Qwen3.8-27B"); got != 60*time.Minute {
		t.Fatalf("思考型模型墙钟应为 60m，实得 %s", got)
	}
}

func TestWallClockNeverBelowRoundTimeout(t *testing.T) {
	for _, m := range []string{"example-35b-v2", "Qwen3.8-27B", "deepseek-v3", "example-moe-36b", "nemotron-4"} {
		w, rt := WallClockFor(m), RoundTimeoutFor(m)
		if w < rt {
			t.Errorf("%s：墙钟 %s < 单轮限时 %s（闸还没到就被掐）", m, w, rt)
		}
	}
}

func TestWallClockPositive(t *testing.T) {
	for _, m := range []string{"", "unknown-model", "Qwen3"} {
		if got := WallClockFor(m); got <= 0 {
			t.Errorf("%q：墙钟必须为正，实得 %s", m, got)
		}
	}
}
