// Package outbudget 按规则 38/42 为对话输出做预算：硬上限 + 按需预留。
package outbudget

// DefaultMaxOut 是 maxOut<=0 时的默认输出 token 上限。
const DefaultMaxOut = 2048

// Clamp 把 maxOut 整定到合法范围：
//   - maxOut<=0 用默认值 DefaultMaxOut
//   - 结果不得超过 hardCap（hardCap>0 时生效）
func Clamp(maxOut, hardCap int) int {
	if maxOut <= 0 {
		maxOut = DefaultMaxOut
	}
	if hardCap > 0 && maxOut > hardCap {
		return hardCap
	}
	return maxOut
}

// Plan 是一次输出硬上限与预留的规划结果。
type Plan struct {
	ReserveOut int    // 输出预留 token（按窗与 maxOut 分配）
	UsableIn   int    // 可留给提示的输入 token = ctxTokens - ReserveOut
	Why        string // 说明文案（压缩提示含 compress；无窗口信息含「不预占」）
}

// Compute 按窗口规模与提示占用分配输出预留与可用输入。
//
//	ctxTokens   窗口总 token（<=0 表示无窗口信息）
//	promptTokens 当前提示已占用的 token（<=0 不参与压缩判定）
//	maxOut      期望输出上限（<=0 用默认值）
//
// 预留下限 = min(maxOut, 512)：正常留 512，窗太小留不动则按窗给。
func Compute(ctxTokens, promptTokens, maxOut int) Plan {
	if ctxTokens <= 0 {
		return Plan{Why: "无窗口信息，不预占"} // 无窗口信息，不预占（不许瞎猜）
	}
	reserve := maxOut
	if reserve > 512 {
		reserve = 512
	}
	if reserve < 0 {
		reserve = 0
	}
	usable := ctxTokens - reserve
	if promptTokens > 0 && usable < promptTokens {
		return Plan{ReserveOut: reserve, UsableIn: usable, Why: "提示已占满，需压缩（compress）"}
	}
	return Plan{ReserveOut: reserve, UsableIn: usable}
}
