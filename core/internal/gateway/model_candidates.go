package gateway

import (
	"sort"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
)

// availableModelCandidates —— 此刻**真驻留**在机群里的其它模型（去重、按名排序、最多 limit 个）。
//
// ★ P0-10（Mr2109 2026-11-21 定）：「模型不可用时返回『限额/原因 + ≤2 个仍可用模型』，
//
//	压缩『卡住→恢复』到 1 轮」。今天的 503 只有 `model not available`，人只能猜哪台还有谁 ——
//	调用方/模型拿到错误后要能**一轮改道**，而不是反复撞同一堵墙。
//
// 判据强度（不留含糊）：
//   - 只认**驻留**（快照的 model = 当前真加载），不认声明清单（models[] 只是"装了"）；
//   - 排除当前请求的那个模型（同名不算候选）；
//   - 至多 limit 个（缺省 2），按名字排序保证可重现。
func (g *Gateway) availableModelCandidates(exclude string, limit int) []string {
	cfg := g.config
	if g.configReloadHook != nil {
		if c := g.configReloadHook(); c != nil {
			cfg = c
		}
	}
	return pickModelCandidates(cfg, func(host string) string {
		if g.store == nil {
			return ""
		}
		snap := g.snapshotFor(host)
		if snap == nil || snap.Model == nil {
			return ""
		}
		return *snap.Model
	}, exclude, limit)
}

// pickModelCandidates —— 纯函数版（单测直接喂假快照，不起网关）。
func pickModelCandidates(cfg *config.FleetConfig, residentOf func(string) string, exclude string, limit int) []string {
	if limit <= 0 {
		limit = 2
	}
	if cfg == nil || residentOf == nil {
		return nil
	}
	names := make([]string, 0, len(cfg.Models))
	for n := range cfg.Models {
		names = append(names, n)
	}
	sort.Strings(names)

	out := make([]string, 0, limit)
	for _, n := range names {
		if strings.EqualFold(strings.TrimSpace(n), strings.TrimSpace(exclude)) {
			continue
		}
		for _, c := range cfg.Models[n] {
			if strings.EqualFold(strings.TrimSpace(residentOf(c.Host)), strings.TrimSpace(n)) {
				out = append(out, n)
				break
			}
		}
		if len(out) >= limit {
			break
		}
	}
	return out
}

// candidatesSuffix —— 拼进错误正文的那一句（空 ⇒ 空串，不改老文案）。
func (g *Gateway) candidatesSuffix(exclude string) string {
	c := g.availableModelCandidates(exclude, 2)
	if len(c) == 0 {
		return ""
	}
	return "；此刻可用模型: " + strings.Join(c, ", ") + "（改用其中之一可立刻恢复）"
}
