// tool_output_budget.go —— 工具输出上限按**最大上下文的 15%** 算（Mr2109 2026-11-26 定）。
//
// 为什么改：读长代码时 16000 字符的硬顶会把一件读成残片，模型只能反复 `--offset` 拼接
// （今天实测一次「读全」变 3–4 次往返，且残片不能用来答「有没有/多少」）。
// 口径：预算 = 15% × 模型上下文（token） × 4（字符/token 的保守折算），再夹在
// [floor=16000, ceiling=150000] 之间 —— floor 保住旧行为下限，ceiling 防一次吐爆上下文。
//
// 两个旋钮（都可缺省）：
//
//	ZERG_TOOL_OUTPUT_MAX      绝对值（字符）· 给了就**不再**按比例算
//	ZERG_MODEL_CONTEXT_TOKENS 模型上下文（token）· 缺省 262144（本机 example-35b-v2 蛋的 -c）
package agent

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
)

const (
	toolOutputFloor          = 16000  // 旧上限：至少不让小模型比以前更差
	toolOutputCeiling        = 150000 // 一次工具输出最多这么多字符（再大就落盘分段）
	toolOutputContextRatio   = 0.15   // 最大上下文的 15%
	charsPerTokenApprox      = 4      // 中英混排的保守折算
	defaultModelContextToken = 262144 // 本机 egg 的 -c（262144）
)

var toolOutputBudgetOnce sync.Once

// toolOutputMaxDefault —— 现算一次（进程内只算一次并播报，便于事后对账）。
func toolOutputMaxDefault() int {
	n := toolOutputFloor
	toolOutputBudgetOnce.Do(func() {
		n = computeToolOutputMax(os.Getenv)
		log.Printf("🧮 工具输出上限=%d 字符（%s）", n, toolOutputBudgetWhy(os.Getenv))
	})
	if n == toolOutputFloor {
		// Once 已跑过时上面拿到的是零值路径 —— 重新算一次（纯函数，开销可忽略）。
		n = computeToolOutputMax(os.Getenv)
	}
	return n
}

// computeToolOutputMax —— 纯函数（单测直接喂 env）。
func computeToolOutputMax(getenv func(string) string) int {
	if v := strings.TrimSpace(getenv("ZERG_TOOL_OUTPUT_MAX")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n // 显式档一律照办（✗ 不夹 —— 运维要能临时放宽/收紧）
		}
	}
	ctx := defaultModelContextToken
	if v := strings.TrimSpace(getenv("ZERG_MODEL_CONTEXT_TOKENS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			ctx = n
		}
	}
	n := int(float64(ctx) * toolOutputContextRatio * charsPerTokenApprox)
	if n < toolOutputFloor {
		n = toolOutputFloor
	}
	if n > toolOutputCeiling {
		n = toolOutputCeiling
	}
	return n
}

// toolOutputBudgetWhy —— 人面口径（日志一行，说明这个数是怎么来的）。
func toolOutputBudgetWhy(getenv func(string) string) string {
	if v := strings.TrimSpace(getenv("ZERG_TOOL_OUTPUT_MAX")); v != "" {
		return "显式档 ZERG_TOOL_OUTPUT_MAX=" + v
	}
	ctx := defaultModelContextToken
	if v := strings.TrimSpace(getenv("ZERG_MODEL_CONTEXT_TOKENS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			ctx = n
		}
	}
	return fmt.Sprintf("上下文 %d token × %.0f%% × %d 字符/token，夹在 [%d,%d]",
		ctx, toolOutputContextRatio*100, charsPerTokenApprox, toolOutputFloor, toolOutputCeiling)
}
