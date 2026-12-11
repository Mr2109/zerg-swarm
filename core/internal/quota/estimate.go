package quota

const (
	// DefaultEstimate 冷启动（无历史）时的预估 token。
	DefaultEstimate int64 = 4096
	// MinEstimate 下限：防止极小预占让闸门形同虚设。
	MinEstimate int64 = 256
)

// EstimateFor 按「上一轮实际用量」推本次预估。
//
// 口径：无历史（<=0）⇒ DefaultEstimate；有历史 ⇒ max(lastActual, MinEstimate)。
// ★ 刻意**不加放大系数**：宁可少占（overshoot 最多一次，实证 ⑥），
//
//	也不要虚假占满窗口把正常调用误拦。
func EstimateFor(lastActual int64) int64 {
	if lastActual <= 0 {
		return DefaultEstimate
	}
	if lastActual < MinEstimate {
		return MinEstimate
	}
	return lastActual
}

// FirstRound 判「是否冷启动首轮」：无历史 ⇒ true（该轮只记账不拦，评审 C8）。
func FirstRound(lastActual int64) bool { return lastActual <= 0 }
