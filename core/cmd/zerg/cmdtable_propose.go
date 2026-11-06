package main

// 命令表 · propose 族（自 main.go 拆出 · 缺口 GAP-20261011-03「按族拆件」）
//
// 为什么拆：main.go 曾用单个 297 条的字面量承载全部命令（4272 行），
// 每次加一条命令都要开窗改同一个巨型文件 ⇒ 多路并发写同一件（现读 14 处未提交 hunk 并存）。
// 拆后：一条命令只动**本族一件**；装配在 main.go 的 init 里（顺序 = 首次出现序，✗ 依赖字面量顺序的代码不会变）。
//
// 纪律：本文件只放**命令表条目**（path/kind/summary/usage/fields/run…），不放实现逻辑。
func cmdtable_propose() []*command {
	return []*command{
		{
			path:    []string{"propose", "ls"},
			kind:    "Proposal",
			summary: "列提案清单：看提了什么（§3.2 propose 那条 · 与 `dev proposal list` 同一份清单的第二个入口）",
			usage:   "zerg propose ls [--state 未决|已批准|已否决] [--grep <词>] [--limit <N>] [--json <字段>]",
			args: []string{
				"`--limit <n>`: 只回最后 n 条（缺省 20 · `0`=不分页 · 砍掉的条数会自报）",
				"`--grep <词>`: 只保留逐行文本含该词的条（可与 --limit 叠 · 零命中 = 空结论退 0）",
			},
			examples: []string{
				"zerg propose ls --grep 收窄口   # 只留**逐行文本**含「收窄口」的条 · 与 --state / --limit 可叠",
				"zerg propose ls --limit 0   # 不分页，全量（缺省只列最后 20 条 · 保尾砍头）",
			},
			fields:   proposalFields,
			endpoint: "",
			run:      cmdProposeLs,
		},
	}
}
