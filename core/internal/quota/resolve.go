package quota

// ResolvedLimit —— 一次「模型 → 某窗口上限」的解析结果。
type ResolvedLimit struct {
	Tier    string
	HitRule string // 来自 TierFor：model@machine / model / wildcard:前缀 / default
	Limit   int64  // 0 = 不限
	Known   bool   // false ⇒ 没有可用配置（调用方放行 + 打 WARN）
}

// ResolveLimit 把 (model, machine, window) 解析成该窗口的生效上限。
//
// 口径（设计 v0.2 §3 / §6）：
//   - c == nil ⇒ Known=false（无配额 = fail-open，不报错）
//   - window 非法 ⇒ 原样返回 ParseWindow 的 error（fail-closed）
//   - tier 名在 Tiers 里查不到 ⇒ Known=false（配置写了档但没定义上限 ⇒ 放行 + WARN，不算错）
//   - 查到 ⇒ Limit 取该 tier 对应窗口字段（0 表示该窗不限）
func ResolveLimit(c *Config, model, machine, window string) (ResolvedLimit, error) {
	w, err := ParseWindow(window)
	if err != nil {
		return ResolvedLimit{}, err
	}
	if c == nil {
		return ResolvedLimit{Known: false, Limit: 0}, nil
	}
	tier, rule, err := c.TierFor(model, machine)
	if err != nil {
		return ResolvedLimit{}, err
	}
	tc, ok := c.Tiers[tier]
	if !ok {
		return ResolvedLimit{Tier: tier, HitRule: rule, Known: false}, nil
	}
	var limit int64
	switch w {
	case WindowDaily:
		limit = tc.Daily
	case WindowWeekly:
		limit = tc.Weekly
	case WindowMonthly:
		limit = tc.Monthly
	}
	return ResolvedLimit{Tier: tier, HitRule: rule, Limit: limit, Known: true}, nil
}
