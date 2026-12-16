package api

// chatStallMSFor —— 按 phase 取「无进展判死」阈值（毫秒）。
// tool 阶段允许更长的静默（工具执行可能耗时），round 阶段用更短的阈值。
func chatStallMSFor(phase string) int64 {
	if phase == "tool" {
		return 1200_000
	}
	return 450_000
}
