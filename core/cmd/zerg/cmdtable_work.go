package main

// cmdtable_work —— work 族：对话的工程原语（读 / 跑 / 看 / 退）。
//
// 为什么不放 dev 族：`TestDevFamilyIsACHangedOnlyRingNoNewReadCommands` 钉死
// 「dev = 变更环（proposal→edit→verify→release）」，只读原语混进去会让那个语义烂掉。
func cmdtable_work() []*command {
	return []*command{
		// ---- work read（只读整件按窗口读 · E1 原语）----
		{
			path:    []string{"work", "read"},
			summary: "按窗口读整件：--path 必填，--offset 1-based（缺省 1）、--limit（缺省 800）；token 25000/字节 256KB 闸门截断并显式标记 + 下一跳配方。替代 code show 只能单行/单段的读法。",
			usage:   "zerg work read --path <仓内相对件> [--offset <N>] [--limit <M>]",
			arity:   "none",
			args:    []string{"--path", "--offset", "--limit"},
			run:     cmdDevRead,
		},
		// ---- work run（跑 test/vet/build，结果结构化 · E2 原语）----
		{
			path:    []string{"work", "run"},
			summary: "跑测试/编译/检查并结构化报告：--test|--vet|--build（缺省 --test）、--pkg（缺省 ./...）、--run（go test 正则）。固定 core/ 模块根；build 只取判决（单包 -o /dev/null · 零制品）、vet 不带 -json（有诊断也退 0 = 假绿）、TMPDIR 不可用回落到系统临时根；失败只回最后 20 行 + FAIL 行；0 个用例必须报非绿。只问「编得过 / 类型面过」用 dev check --syntax，要跑用例才用本条 —— 不另开 dev build。",
			usage:   "zerg work run [--cmd <shell>] [--test] [--vet] [--build] [--pkg <包>] [--run <正则>] [--repeat <n>] [--test-timeout <时长>] [--neg-file <件> --neg-find <原文> --neg-replace <改后>]",
			arity:   "none",
			args:    []string{"--test", "--vet", "--build", "--pkg", "--run", "--repeat", "--test-timeout", "--neg-file", "--neg-find", "--neg-replace", "--cmd"},
			run:     cmdDevRun,
		},
		// ---- work diff（看改动 · 默认 stat · E1 原语）----
		{
			path:    []string{"work", "diff"},
			summary: "看改动：默认给 --stat 统计；--file（可多次）/--staged 收窄；超 --max-chars（缺省 30000）落盘给件路径 + 前 2000 字符。git 退出码 1（有差异）按成功处理。",
			usage:   "zerg work diff [--file <件>]… [--staged] [--stat] [--max-chars <N>]",
			arity:   "none",
			args:    []string{"--file", "--staged", "--stat", "--max-chars"},
			run:     cmdDevDiff,
		},
		// ---- work revert（按内容桶回滚 · E3 原语）----
		{
			path:    []string{"work", "revert"},
			summary: "回滚一件到内容桶里的某个版本：--file 必填、--sha 必填；桶里没有该 sha 直接失败（不编内容）；恢复前先存当前版本，恢复后按 sha 复核。",
			usage:   "zerg work revert --file <仓内相对件> --sha <16..64 位十六进制>",
			arity:   "none",
			args:    []string{"--file", "--sha"},
			run:     cmdDevRevert,
		},
		// ---- work tmp（临时残留件盘查 / 可选清理 · 缺口 GAP-20261102-05 · P2）----
		// 为什么在 work 族：它是「对话的工程原语」里的**看盘 + 回收**一格；✗ 进 dev 族
		// （那一族被 `TestDevFamilyIsACHangedOnlyRingNoNewReadCommands` 钉死为变更环）。
		{
			path:    []string{"work", "tmp", "list"},
			summary: "只读盘点临时残留件：扫仓根与状态目录里的 `.tmp-*` / `*.tmp`，逐件给 `路径 · 字节 · 年龄 · 是否被进程持有 · 建议（可删/存疑）`；零删除、不通配；有残留也退 0 · 扫不全退 8（缺口 GAP-20261102-05）",
			usage:   "zerg work tmp list [--root <目录>]… [--hours <N>]",
			arity:   "none",
			args:    []string{"--root", "--hours"},
			run:     cmdWorkTmpList,
		},
		{
			path:    []string{"work", "tmp", "clean"},
			opened:  true,
			danger:  &dangerSpec{dangerD3, "（临时残留件）", "`--yes` 真删临时残留件（`.tmp-*` / `*.tmp` · 删前逐件点名；被进程持有 / git 跟踪 / 年龄不到 24h 的**永不删**）—— 删件**不可逆**", "family_work_tmp.go:496-520（`--yes` ⇒ 真删）· GAP-20261102-05 · T68 普查", false, dangerScopeRepo},
			summary: "清理临时残留件：**缺省干跑**（逐件给 将删/跳过 + 原因，零删除）· 真删必须 `--yes` 且删前逐件点名 · 被进程持有 / 已 git 跟踪 / 年龄不到（缺省 24h）的件**永不删** · 扫不了退 8（不给结论、一件不删）· 参数非法退 2",
			usage:   "zerg work tmp clean [--hours <N>] [--root <目录>]… [--dry-run | --yes]",
			arity:   "none",
			args:    []string{"--hours", "--root", "--dry-run", "--yes"},
			run:     cmdWorkTmpClean,
		},
	}
}
