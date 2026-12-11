package quota

// Decision —— 一次准入判定的结果（纯数据：便于落日志、便于断言）。
type Decision struct {
	Allow    bool
	Cause    string // Allow=false 时："limit_exceeded"；首轮豁免时 Allow=true 且 Cause="first_round_exempt"
	Window   Window
	Used     int64
	Limit    int64 // 生效上限（0 = 不限）
	Estimate int64
	Relaxed  bool // 是否被临时放宽上限覆盖
}

// Decide 多窗叠加判定（设计 v0.2 §3「先撞哪个算哪个」）。
//
// ★ 顺序固定 daily → weekly → monthly：**先撞哪个算哪个**，不取最严、不取最松。
// ★ firstRound（评审 C8）：冷启动首轮只记账不拦 —— 新模型没有历史时预估必然偏，
//
//	第一轮就拒会把"第一次尝试"变成"永远试不了"。
//
// ★ relax>0（评审 B3）：临时放宽直接覆盖该次判定用的上限（Relaxed=true 便于日志区分）。
func Decide(cfg TierConfig, relax int64, usedOf func(Window) int64, estimate int64, firstRound bool) Decision {
	if firstRound {
		return Decision{
			Allow: true, Cause: "first_round_exempt", Window: WindowDaily,
			Used: usedOf(WindowDaily), Limit: cfg.Daily, Estimate: estimate,
		}
	}
	order := [...]Window{WindowDaily, WindowWeekly, WindowMonthly}
	limits := map[Window]int64{
		WindowDaily: cfg.Daily, WindowWeekly: cfg.Weekly, WindowMonthly: cfg.Monthly,
	}
	last := WindowDaily
	lastLimit := int64(0)
	for _, w := range order {
		limit := limits[w]
		relaxed := false
		if relax > 0 {
			limit = relax
			relaxed = true
		}
		if limit == 0 { // 0 = 不限 ⇒ 该窗不参与判定
			continue
		}
		last = w
		lastLimit = limit
		used := usedOf(w)
		if used+estimate > limit {
			return Decision{Allow: false, Cause: "limit_exceeded", Window: w,
				Used: used, Limit: limit, Estimate: estimate, Relaxed: relaxed}
		}
	}
	// ★ 生效上限要回「判定时用的那个值」（含 relax 覆盖），不是原始配置值：
	//   否则 relax 生效时日志里 Limit 会印 0（不限），与"本次按 5000 放行"自相矛盾。
	return Decision{Allow: true, Window: last, Used: usedOf(last),
		Limit: lastLimit, Estimate: estimate, Relaxed: relax > 0}
}
