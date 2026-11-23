package api

import (
	"strconv"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// EnvTaskCompactBudget 任务路径的压缩预算覆盖（正整数 token）。
const EnvTaskCompactBudget = "ZERG_CHAT_COMPACT_BUDGET"

// taskCompactBudget —— 任务路径的压缩预算（Mr2109 2026-11-23 定：**可用窗口的一半**）。
//
// 为什么必须按模型窗口算：loopcore 的缺省 `compactDefaultBudget=32000` 与真实窗口无关。
// 262K 的模型在任务里只拿到 32K（12%）⇒ 提示+工具面几轮撞线，连压 2 次仍超即
// `compression_exhausted`（实测 11 轮终态），任务全部“跑不动”，看着像模型不行。
//
// 口径（写死）：
//   - 有 `ZERG_CHAT_COMPACT_BUDGET` 正整数 ⇒ 原样用（运维显式覆盖）；
//   - 否则 = 可用窗口 / 2（可用窗口由 chat.CompactThresholdFor 扣掉 system/tools/输出预留/余量）；
//   - 下限 32000（不倒退于旧缺省）；上限 = 可用窗口（不许超过窗口）。
//   - 取不到窗口（Avail=0）⇒ 0（交回 loopcore 缺省，fail-closed 不乱猜）。
func taskCompactBudget(model, sysPrompt string, getenv func(string) string) (budget, avail int) {
	ro := chat.CompactThresholdFor(model, sysPrompt, "")
	avail = ro.Avail
	if avail <= 0 {
		return 0, 0
	}
	b := avail / 2
	if getenv != nil {
		if n, err := strconv.Atoi(strings.TrimSpace(getenv(EnvTaskCompactBudget))); err == nil && n > 0 {
			b = n
		}
	}
	if b < 32000 {
		b = 32000
	}
	if b > avail {
		b = avail
	}
	return b, avail
}
