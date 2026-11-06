package main

// 命令表 · plan 族（自 main.go 拆出 · 缺口 GAP-20261011-03「按族拆件」）
//
// 为什么拆：main.go 曾用单个 297 条的字面量承载全部命令（4272 行），
// 每次加一条命令都要开窗改同一个巨型文件 ⇒ 多路并发写同一件（现读 14 处未提交 hunk 并存）。
// 拆后：一条命令只动**本族一件**；装配在 main.go 的 init 里（顺序 = 首次出现序，✗ 依赖字面量顺序的代码不会变）。
//
// 纪律：本文件只放**命令表条目**（path/kind/summary/usage/fields/run…），不放实现逻辑。
func cmdtable_plan() []*command {
	return []*command{
		{
			path:    []string{"plan"},
			kind:    "Plan",
			summary: "算计划、出意图件：产出一份意图件（M6 包封 · F1–F7 + 四附加件）· 写意图件要 `--yes`（默认档 fail-closed）",
			usage:   "zerg plan <族> <动作> <对象…> [--node 名]… [--expect 旧值] [--target-ref <编号>] [--target <名>] [--out <件>] [--dry-run | --yes] [--json <字段>]",
			arity:   "any",
			args:    []string{"族（= target.kind）", "动作", "对象名"},
			fields:  planFields,
			// 授权侧（`GAP-20260927-140` ①）：真写意图件（`--out <件>` 或 `$ZERG_PLAN_DIR`）而修前无
			// `danger` ⇒ 默认档零授权写。fail-closed 落在写盘点（见 `cmdPlan`）。
			danger:   &dangerSpec{dangerD2, "（意图件落点）", "写一份意图件（`--out <件>` 或 `$ZERG_PLAN_DIR` 缺省 ~/.zerg/plans/<plan_id>.json）", "GAP-20260927-140 ① · GAP-20260927-90 · 同族先例 doc meta fill（D2）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdPlan,
		},
		{
			path:     []string{"plan", "check"},
			kind:     "PlanCheck",
			summary:  "机检一份意图件（只读 · 十条逐条点名）：plan_id 形态 / step 从 1 连续 / cmd 首词在命令树 / effect=write 的 targets 与 rollback / expect_rc 闭集 / preconditions.snapshot 覆盖 targets / check_cmd 与 check_expect_rc 成对 / cmd 占位已展开 / 重复 targets 的 why —— 全过 ⇒ 0 · 任一处判红 ⇒ 2（判词点名步号与字段）",
			usage:    planCheckUsage,
			arity:    arityAny,
			args:     []string{"件（意图件路径 · 仓根相对或绝对）"},
			fields:   []string{"step", "field", "expect", "got", "verdict"},
			examples: []string{"zerg plan check /tmp/demo-plan.json"},
			endpoint: "",
			opened:   true,
			run:      cmdPlanCheck,
		},
		{
			path:    []string{"plan", "run"},
			kind:    "PlanRun",
			summary: "执行一份已签意图件（七段流水线：机检 → 验签 → 陈旧 → 消费 → 执行 → 自检 → 回执）：四门任一不过 ⇒ 一步不跑、退 2；动手之后对不上 ⇒ 退 1（跑起来了，但没照计划落）· `--dry-run` 只判四门（不跑步、不消费签名、不落回执）· 缺 `--yes` ⇒ 不执行",
			usage:   "zerg plan run <计划件> [--sig <批件>] [--json <字段>] [--dry-run | --yes]",
			arity:   arityAny,
			args:    []string{"计划件（意图件路径 · 仓根相对或绝对）"},
			fields:  []string{"plan_id", "plan_path", "sig_path", "mode", "status", "rc", "output"},
			// 副作用面取「不确定」：逐步执行的是计划件里写死的 `cmd`（参数决定落到仓内 / 仓外 / 远端），
			// 本命令自己不另写一件 —— 照同族 `fs run` 的同一格口径（缺 `--yes` fail-closed）。
			danger:   &dangerSpec{dangerD2, "（计划件 · 逐步的 `cmd`）", "按已签计划逐步起 `/bin/sh -c`（每步 rc 与 `expect_rc` 不等即停；四门任一不过 ⇒ 一步不跑）· 回执与消费账落状态目录", "L1-T4b 执行段 · 同族先例 approve plan（D2）· fs run（执行面）", false, dangerScopeUnknown},
			opened:   true,
			endpoint: "",
			run:      cmdPlanRun,
		},
	}
}
