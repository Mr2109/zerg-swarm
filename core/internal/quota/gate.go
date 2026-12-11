package quota

import (
	"fmt"
	"time"
)

// Gate —— 额度闸门的「总装」：解析 → 放宽 → 判定 → 落预占 → 出日志。
//
// 分工（设计 v0.2 §5）：本类型**不做 IO 生命周期管理**（Store 由调用方开/关），
// 也不碰 loopcore —— 轮前调 Admit（拿 Allow + 日志行），轮末调 Store.Settle。
type Gate struct {
	Store *Store
	Cfg   *Config
	Loc   *time.Location
	Now   func() time.Time // 可注入（测试）；nil ⇒ time.Now
}

// AdmitReq 一次准入请求。
type AdmitReq struct {
	CallID, Model, Machine, TaskID, SessionID string
	Tier                                      string // 空 ⇒ 由 Cfg 解析
	Window                                    string // "daily" / "weekly" / "monthly"
	Estimate                                  int64
	FirstRound                                bool // 冷启动首轮：只记账不拦（评审 C8）
}

// AdmitResult 判定结果 + 可直接打的日志行。
type AdmitResult struct {
	Allow bool
	Cause string
	Log   string
	Limit int64
	Used  int64
	// Tier / WindowStart —— 结算时 Settle 要用（调用方不该自己再算一遍，避免两处口径漂）。
	Tier        string
	WindowStart int64
}

func (g *Gate) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

// Admit 判定一次调用能不能放行；放行时**顺手落预占**（hold），轮末由 Settle 结算。
func (g *Gate) Admit(req AdmitReq) (AdmitResult, error) {
	now := g.now()
	w, err := ParseWindow(req.Window)
	if err != nil {
		return AdmitResult{}, err
	}
	// ① 无配置 ⇒ fail-open（设计 §6「文件缺失」）
	if g.Cfg == nil {
		return AdmitResult{Allow: true, Cause: "no_config"}, nil
	}
	rl, err := ResolveLimit(g.Cfg, req.Model, req.Machine, req.Window)
	if err != nil {
		return AdmitResult{}, err
	}
	tier := req.Tier
	if tier == "" {
		tier = rl.Tier
	}
	// ② 配置里没有这个档的上限 ⇒ 放行 + 由调用方打 WARN
	if !rl.Known {
		return AdmitResult{Allow: true, Cause: "unknown_tier", Limit: rl.Limit}, nil
	}
	start, _, err := WindowStart(now, w, g.Loc)
	if err != nil {
		return AdmitResult{}, err
	}
	// ③ 临时放宽（失败不致命：按没有处理）
	relax, okRelax, _ := g.Store.ActiveRelax(req.Model, req.Window, now.Unix())
	if !okRelax {
		relax = 0
	}
	cfg := g.Cfg.Tiers[tier]
	usedOf := func(w Window) int64 {
		s, _, werr := WindowStart(now, w, g.Loc)
		if werr != nil {
			return 0
		}
		u, uerr := g.Store.Used(tier, s)
		if uerr != nil {
			return 0
		}
		return u
	}
	d := Decide(cfg, relax, usedOf, req.Estimate, req.FirstRound)
	res := AdmitResult{Allow: d.Allow, Cause: d.Cause, Limit: d.Limit, Used: d.Used,
		Tier: tier, WindowStart: start}
	// ④ 放行 ⇒ **走 Reserve 做原子占位**。
	//   ★ 2026-12-09 自查修正：原先这里是「Used() + InsertHold()」两次往返，
	//     两者之间没有互斥 ⇒ 并发两路能同时通过（TOCTOU 超发）。Reserve 把
	//     「读 Used → 比较 → 插 hold」放在同一把锁里，才是真的 CAS。
	//   Decide 仍保留：它负责多窗口的可读判定与首轮豁免，Reserve 只对**最终生效窗口**做原子占位。
	if d.Allow && !req.FirstRound && d.Limit > 0 {
		rr, rerr := g.Store.Reserve(ReserveReq{
			CallID: req.CallID, Tier: tier, OwnerSession: req.SessionID,
			WindowStart: start, Estimate: req.Estimate, Limit: d.Limit,
			// ★ 必须给过期时间：不给就是 0（1970 已过）⇒ hold 立刻「过期」，
			//   Used() 不计它 ⇒ 闸门形同虚设（实测抓到的就是这一条）。
			ExpiresAt: now.Add(10 * time.Minute).Unix(),
		})
		if rerr != nil {
			return res, fmt.Errorf("quota: 占位失败（按拒处理，不静默放行）: %w", rerr)
		}
		if !rr.OK {
			// 并发下被别的调用抢先占满：按撞线处理（Cause 用 Reserve 给的）
			res.Allow = false
			res.Cause = rr.Cause
			res.Used = rr.Used
			d.Allow = false
			d.Used = rr.Used
		}
	} else if d.Allow && !req.FirstRound {
		// Limit==0（不限）⇒ 只记账：也要落一条 hold 以便轮末结算
		exp := now.Add(10 * time.Minute).Unix()
		if herr := g.Store.InsertHold(req.CallID, "", req.SessionID, tier, start, req.Estimate, exp); herr != nil {
			return res, fmt.Errorf("quota: 落预占失败（按拒处理，不静默放行）: %w", herr)
		}
	}
	decision := "allow"
	if !d.Allow {
		decision = "reject"
	}
	res.Log = FormatHitLog(HitLog{
		TS: now.Unix(), TaskID: req.TaskID, SessionID: req.SessionID,
		Model: req.Model, Machine: req.Machine, Tier: tier, Window: req.Window,
		WindowStart: start, Used: res.Used, Estimate: req.Estimate, Limit: res.Limit,
		HitRule: rl.HitRule, Decision: decision, Source: "quota_window",
	})
	return res, nil
}
