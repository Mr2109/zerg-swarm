// Package unattended 实现「无人值守高危冻结」裁决（设计稿规则 33 · R8）。
//
// 无人能签字时，高危指挥件必须硬冻结：不许执行，且进程以非 0 退码结束。
package unattended

// Mode 表示当前值守模式。
type Mode string

const (
	// ModeAttended 有人值守：可签字放行。
	ModeAttended Mode = "attended"
	// ModeUnattended 无人值守：高危指挥件必须硬冻结。
	ModeUnattended Mode = "unattended"
)

// Action 是一个待判定的指挥件。
type Action struct {
	Name string
	Risk string // 闭集：low | high
}

// Verdict 是 Judge 的裁决结果。
type Verdict struct {
	Freeze   bool
	ExitCode int
	Why      string
}

// exitCodeFrozen 是无人值守下高危冻结的退码（非 0）。
const exitCodeFrozen = 3

// judgeRisk 把 Risk 归一：不在闭集（含空串）按 high 处理（fail-closed，
// 不许把未知风险当低危）。
func judgeRisk(risk string) string {
	if risk == "low" {
		return "low"
	}
	return "high"
}

// Judge 依据当前值守模式与待执行动作集合作出裁决。
//
// 规则（设计稿规则 33 · R8）：
//   - ModeUnattended 且任一 high ⇒ 硬冻结（Freeze=true、ExitCode=3，非 0）。
//   - ModeUnattended 且全 low ⇒ 低危放行（不冻结、ExitCode=0）。
//   - ModeAttended ⇒ 一律不冻结（ExitCode=0）。
//   - Risk 不在闭集（含空串）按 high 处理（fail-closed）。
func Judge(m Mode, acts []Action) Verdict {
	if m == ModeAttended {
		return Verdict{Freeze: false, ExitCode: 0, Why: "有人值守，可签字放行"}
	}

	var firstHigh *string
	for i := range acts {
		if judgeRisk(acts[i].Risk) == "high" {
			name := acts[i].Name
			firstHigh = &name
			break
		}
	}

	if firstHigh == nil {
		return Verdict{Freeze: false, ExitCode: 0, Why: "无人值守，全低危放行"}
	}

	return Verdict{
		Freeze:   true,
		ExitCode: exitCodeFrozen,
		Why:      "无人值守，高危冻结：" + *firstHigh,
	}
}
