// route_resident_hint.go —— 路由失败时给「现驻件」建议（GAP-20261205-11）。
//
// 为什么有这一件：会话默认点名的模型与**实际驻留**脱节时（例：默认点名 example-35b-v2，
// 而该机现驻 qwen4-35b），路由只回一句「机群内无其它已驻留候选可退（不做静默降级）」
// ⇒ 调用方（Hermes / zerg chat）只能瞎猜该点名谁。这一件把「机群里现在真驻留着的件」
// 列成一句可点名的建议，附在错误串尾。
//
// 纪律（与「不猜前态」同族）：
//   - 只读心跳快照的 resident[]（后端管理器实测）；✗ 声明清单不算、✗ 不编名字；
//   - 只列 residentStateServing 为真的（crashed/zombie/stopped 一类「在册但已死」不列）；
//   - 状态未知（空）不当「没有」（照旧放行，与 modelEvidenceOf 同口径）；
//   - 一台驻留都没有 ⇒ 空串（调用方据此不加那句，不拿空话凑）；
//   - 刚冷启失败的那台不算建议（它刚证明跑不起来）。
package gateway

import (
	"path/filepath"
	"strings"
)

// residentHint 是一条「现驻件」建议的最小事实（展示名 + 机器 + 状态）。
type residentHint struct {
	name  string // 展示名：别名优先，其次权重文件名
	host  string // 机器名
	state string // 驻留状态原样（判活交给 residentStateServing）
}

// residentHintName 定展示名：别名优先；别名空 ⇒ 权重文件名去 .gguf 后缀；都没有 ⇒ 空（✗ 不编）。
func residentHintName(alias, file string) string {
	if n := strings.TrimSpace(alias); n != "" {
		return n
	}
	base := filepath.Base(strings.TrimSpace(file))
	if base == "" || base == "." || base == "/" {
		return ""
	}
	return strings.TrimSuffix(base, ".gguf")
}

// formatResidentHints 把建议列成一句 "名字@机器 · 名字@机器"（最多 limit 条）。
// 状态不可服务的、没名字的、没机器的一律不列；limit<=0 ⇒ 空（✗ 不当「不限」）。
func formatResidentHints(items []residentHint, limit int) string {
	if limit <= 0 {
		return ""
	}
	out := make([]string, 0, limit)
	for _, it := range items {
		if len(out) >= limit {
			break
		}
		if it.name == "" || it.host == "" {
			continue
		}
		if !residentStateServing(it.state) {
			continue
		}
		out = append(out, it.name+"@"+it.host)
	}
	return strings.Join(out, " · ")
}

// residentHints 现读机群快照，列出现在真驻留着的件（排除 excludeHost）。
// 零值 Gateway / 无配置 / 无快照 / 无驻留 ⇒ 空串（不 panic、✗ 不编）。
func (g *Gateway) residentHints(excludeHost string, limit int) string {
	if g == nil || limit <= 0 || g.currentConfig() == nil {
		return ""
	}
	items := make([]residentHint, 0, limit)
	for host := range g.currentConfig().Fleet {
		if host == excludeHost {
			continue
		}
		snap := g.snapshotFor(host)
		if snap == nil {
			continue
		}
		for _, r := range snap.Resident {
			items = append(items, residentHint{
				name:  residentHintName(r.Alias, r.File),
				host:  host,
				state: r.State,
			})
		}
	}
	return formatResidentHints(items, limit)
}
