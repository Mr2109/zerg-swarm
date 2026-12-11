package main

// 命令表 · gap 族（自 main.go 拆出 · 缺口 GAP-20261011-03「按族拆件」）
//
// 为什么拆：main.go 曾用单个 297 条的字面量承载全部命令（4272 行），
// 每次加一条命令都要开窗改同一个巨型文件 ⇒ 多路并发写同一件（现读 14 处未提交 hunk 并存）。
// 拆后：一条命令只动**本族一件**；装配在 main.go 的 init 里（顺序 = 首次出现序，✗ 依赖字面量顺序的代码不会变）。
//
// 纪律：本文件只放**命令表条目**（path/kind/summary/usage/fields/run…），不放实现逻辑。
func cmdtable_gap() []*command {
	return []*command{
		// ── `gap` 族（缺口 · 设计稿 `设计-命令面-gap族-v1.0-20260923.md` §二/§五）────────────
		//   三条：`ls` 只读 · `add` 写（留证据）· `verify` 写（改状态）。**不新增顶层命令**；
		//   真源 = `<状态目录>/zerg-cli-gaps.jsonl`（不在任何仓里）；审计进 `dev edit` 同一件。
		//   ★ 矩阵 13 格与基线计数**同批**（`H-2`：分批 ⇒ 门⑬ `R4` 判幽灵调用）。
		{
			path:    []string{"gap", "ls"},
			kind:    "GapList",
			summary: "列缺口清单（只读，不写账、不写审计）· **缺省只列未闭**（仍缺/已派/已立项/回归）；全量要显式 `--all` · 可按状态/优先级/影响面/**归类桶**（`--kind`：映射账内 `solved_kind`，`实现`/`销案`/`前提不成立` 原样取、其余一律 `未分类` ⇒ 四桶并集 = 全集；`部分` 请用 `--solved-kind`）收窄 · 账内出现取值表外的值 ⇒ 判红并点名到行 · **首行无条件给汇总**（`账内 N 条 · 命中 M 条（本次显示前 K 条）`）· `--count-only` 只回三枚数（`--json` ⇒ `{total,matched,shown}`）· `--summary` 按状态/归类桶给分布（不列条目）· 一页硬顶对 `--all` 同样生效",
			usage:   "zerg gap ls [--state <仍缺|已派|已立项|已解|回归|不做>…] [--all] [--prio P0|P1|P2] [--impact <命令面|门禁面|文档面|公开面|换件面|归档面>] [--unit <件路径|目录前缀>] [--module <模块前缀>] [--grep <关键词>] [--qid <Q-NNN>] [--untriaged] [--kind <实现|销案|前提不成立|未分类>] [--solved-kind <实现|销案|前提不成立|部分|未分类>] [--count-only] [--summary] [--limit <N>] [--out <件>] [--json <字段>]",
			// ★ 本单追加（P93 同族 · T34）：`--by` 是**全族共用**的取值旗标（`dev proposal` / `gap add` 在用），
			//   `gap ls` 不认它 ⇒ 实现件入口 `inv.hasFlag("--by")` 拒执 rc=2（此前静默吞 ⇒ 表格档零命中 rc=1）。
			//   帮助面**必须点名**这条口径（不然读方只看见「rc=2」，以为是自己敲错）：放在「示例：」行里
			//   —— 它既是可照抄的正路（`--summary` 三格），也逐字写了 `--by` 的处置；✗ 不写进 usage 串
			//   （那里写 `--by` = 声称本命令认它，与拒执自相矛盾）。
			examples: []string{"zerg gap ls --summary   # 按状态分布（仍缺/已解/不做 三格恒出）· 按状态分组只有这张脸：`--by` 不属本命令 ⇒ 真给 rc=2 并逐字点名，✗ 不静默零命中",
				"zerg gap ls --all --out <件>   # 全量正文逐字节落盘（stdout 只回回执：路径 + 字节数 + sha256 前 16）—— 千余行的账不再被单次回包窗口吃掉"},
			fields:   gapListFields,
			endpoint: "",
			run:      cmdGapLs,
			// ★ `GAP-20260928-163`（2026-10-10 · 本枚）：`truncated`/`hits`/`total` 走**可选字段层**
			//   （`optFields`）—— 跑级截断自报的直读口，让**全量档与收窄档同尺**（两档都点得出这
			//   三格，同源 = 与 `meta.total`/`meta.hits`/`inv.markTruncated()` 同一份
			//   `total`/`hits`/`cut`）；登在出口白名单里、`--json` 点得出来，但**不进** `fields`
			//   那份冻结帮助 / 文档导出面字段表（与 `code find` 的 `count` 同一体例）⇒ 不造
			//   「表列着、面不产出」的反例，也无需重生成命令页。
			//   ★ 本枚（缺口 `GAP-20260928-54`）：`triage_batch` 同样走**可选字段层**（`optFields`）—— 分诊批次
			//   标记的直读口，登在出口白名单、`--json` 点得出来，但**不进** `fields` 那份冻结帮助 /
			//   文档导出面字段表（与 `truncated`/`hits`/`total`、`code find` 的 `count` 同一体例）
			//   ⇒ 无需重生成命令页，也不造「表列着、面不产出」的反例。
			// ★ 缺口 GAP-20260927-322（批⑤ · 2026-10-13）：`frozen`（账真源**读面冻结锚**：sha16 · 行数 ·
			//   读时点）同走**可选字段层** —— 登在出口白名单、`--json` 点得出来，但不进 `fields` 冻结表。
			optFields: []string{"truncated", "hits", "total", "triage_batch", "file", "frozen",
				// ★ 缺口 `GAP-20260926-70`（2026-10-23 · 本枚）：`qid` / `qid_source` —— 缺口 ↔ 版账
				//   `Q-NNN` 的机器可读对应（反查轴 `--qid <Q-NNN>` 的逐条回吐口）。同走**可选字段层**
				//   ⇒ 点得出来、不进 `fields` 冻结表（无需重生成命令页）；老行没有这两格 ⇒ 空串不出键。
				"qid", "qid_source"},
		},
		// ★ `gap status` —— **排行面**（批1 第四片 · 只读面 · 2026-09-28）：按件（`--by unit` · 缺省）
		//   或按模块（`--by module`）分桶排行；**批4 第二片**再加 `--by tier`（按判据分级分桶 ——
		//   真判据 / 占位 / 无 三桶，列 = 条数 + 其中仍缺 + 其中已解，表尾固定两行：守恒式自校
		//   「三桶之和 == 总账」（不等 ⇒ 判红 1 并打印两数）+ 占位桶只报告（不退码））。
		//   实现件 = `family_gap.go:cmdGapStatus`。
		//   排序两键（都写进表头）：① 未闭降序 ② 近邻量化 P0/P1/P2 降序；对账等式自校
		//   （Σ(有件桶未闭) + 无件桶 == 账内仍缺）；带 `query_ts` / `ledger_sha16`（两个时刻的排行才可比）。
		{
			path:     []string{"gap", "status"},
			kind:     "GapStatus",
			summary:  "看缺口统计：还剩多少、按模块统计（只读）· 按件（`--by unit` 缺省）/ 按模块（`--by module`）/ 按检查命令分级（`--by tier`）/ 按入账日（`--by day`）/ 按命令族（`--by family`）分桶 · 逐桶给 未闭/已解/净 + P0/P1/P2 计数 · 守恒式对不上 ⇒ 判红 1 并打印两数 · 读不到账本 ⇒ 8",
			usage:    "zerg gap status [--by <unit|module|tier|day|family>] [--top <N>] [--bucket <桶名>…] [--state <仍缺|已派|已立项|已解|回归|不做>…] [--prio P0|P1|P2] [--impact <命令面|门禁面|文档面|公开面|换件面|归档面>] [--unit <件路径|目录前缀>] [--module <模块前缀>] [--grep <关键词>] [--json <字段>]",
			fields:   gapStatusFields,
			endpoint: "",
			run:      cmdGapStatus,
		},
		// ★ `gap plan` —— **作业单六件**（批3 第二片 · 只读面 · 2026-09-28 · 设计稿 §3.C `C1` + §11.3）。
		//   选择器 = 第一个位置参数（件路径或模块目录前缀 · 与 `gap ls --unit/--module` 同口径）；
		//   `--module` 声明按模块面算（前导匹配）；`--top N` 一页硬顶（缺省 20 · 上限同 `gapLsRowCap`）。
		//   输出六件（设计稿 §11.3 逐字）：① 该桶全部未闭（按 prio 排序）② 出口判据 = 该桶未闭归零
		//   （回显现读未闭数）③ 建议允许面（件清单）④ 禁碰面（建议值 + 理由）⑤ 占用状态（桶内 `已派`
		//   条逐条点名卵号 · 判据 2 `M-32`）⑥ 派单模板骨架（目标/允许面/禁碰面/出口判据/时限 · 无占位符）。
		//   ★ **零未闭 ≠ 空件**（桶内有条目而 `仍缺==0` ⇒ 照出六件、真报未闭 0、退码 0）；选择器零命中 ⇒ 1。
		//   实现件 = `family_gap.go:cmdGapPlan`。
		{
			path:     []string{"gap", "plan"},
			kind:     "GapPlan",
			summary:  "把还没解决的缺口整理成可直接派单的作业单（只读；六件，未闭环清单按优先级排，--top 一页封顶）",
			usage:    "zerg gap plan <件路径|模块目录前缀> [--module <模块前缀>] [--unit <件路径|目录前缀>] [--top <N>] [--allow-drifted] [--json <字段>]",
			arity:    "any",
			args:     []string{"选择器（件路径或模块目录前缀 · **恰好一个** —— 与 `gap ls --unit/--module` 同口径，含「无件」闭集取值）"},
			fields:   gapPlanFields,
			opened:   true,
			endpoint: "",
			run:      cmdGapPlan,
		},
		// ★ 批3 第四片（2026-09-28）：`gap receipt check` / `gap receipt apply` —— **回执收件面**。
		//   设计出处：§三十四 `O-12`（卵回执结构规范化：`closed_ids[]` 必填 · 取代散文）+
		//   施工清单 3-4（回执缺栏即拒收 · 闭案与账一一对应）。实现件 = `family_gap.go`。
		//   ★ 回执形状本片取定（设计稿只钉死 `closed_ids` 一名）：`egg` / `readings[]`（每条 `gap_id`+`result`）/
		//   `conclusion` / `closed_ids[]`（键必须在 · 可为空数组）—— 缺栏 ⇒ 2 并点名缺哪栏。
		{
			path:     []string{"gap", "receipt", "check"},
			kind:     "GapReceiptCheck",
			summary:  "检查一份卵回执是否合规（只读；验四必填栏：卵号、逐条读数、结论、closed_ids）",
			usage:    "zerg gap receipt check <回执件路径> [--json <字段>]",
			arity:    "any",
			args:     []string{"回执件路径（**恰好一条** JSON 件）"},
			fields:   gapReceiptCheckFields,
			endpoint: "",
			run:      cmdGapReceiptCheck,
		},
		// ★ 缺口账 `GAP-20260928-184` 第三面（2026-10-10）：`gap receipt new` —— **卵闭案回执的生产者**。
		//   病：`gap receipt check` 要四栏卵闭案回执形状，而全仓只有 `check`/`apply`、**零产生口**
		//   （存量 receipts 全是 `dev receipt` 轮级交接回执族）。治：立合法产生口（同族 `dev receipt new` 体例）·
		//   落件沿用 receipts 目录但文件名前缀 `GR-`、件内四栏自证 ⇒ 与 `<R-…>` 族可自我区分；
		//   `check` 亦按签名键（`round_id`）判族（错族显式点名，不当「缺 4 栏」）。实现件 = `family_gap.go`。
		{
			path:     []string{"gap", "receipt", "new"},
			kind:     "GapReceiptNew",
			summary:  "生成一份卵闭案回执（写面；D2 档；缺 --yes 退 2；落到 receipts 目录）",
			usage:    "zerg gap receipt new --egg <卵号> --reading <缺口号=结果>… --conclusion <结论> [--closed-id <GAP id>]… [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"（不收位置参数 —— 四栏走旗标）"},
			fields:   gapReceiptNewFields,
			danger:   &dangerSpec{dangerD2, "卵闭案回执件", "落一件卵闭案回执（状态目录 `receipts/GR-<卵号>-<时刻>.json`）—— 逐条读数 + 结论 + 闭案号（可逆：删该件即回原态）", "缺口账 GAP-20260928-184 第三面（缺口账与自进化 · 2026-10-10）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapReceiptNew,
		},
		{
			path:     []string{"gap", "receipt", "apply"},
			kind:     "GapReceiptApply",
			summary:  "按回执闭案、批量关闭（写面 · 缺 `--yes` ⇒ 2）：把 `closed_ids` 逐条改 `已解`（走现有改态路径，不另开写路）· 缺 `--evidence` ⇒ 2 · 有冲突号（账里非 `已派`）⇒ 2 且不动账 · 成败后回显逐条改前→改后计数 · 审计进 `edit_audit.jsonl`",
			usage:    "zerg gap receipt apply <回执件路径> --evidence <一句话> --yes [--by <谁>] [--solved-kind <实现|销案|前提不成立|部分>] [--before-cmd <命令>] [--after-cmd <命令>] [--before-read <读数>] [--after-read <读数>] [--json <字段>]",
			arity:    "any",
			args:     []string{"回执件路径（**恰好一条** JSON 件）"},
			fields:   gapReceiptApplyFields,
			danger:   &dangerSpec{dangerD2, "回执件（`closed_ids`）", "把回执 `closed_ids[]` 里的号在真源逐条改 `已解`（`state`/`solved_at`/`solved_evidence`）+ 审计逐条一行（可逆：照审计那一格回写）；缺栏 / 冲突号 ⇒ 2（一个字节都不写）", "批3 第四片（缺口账与自进化 · 2026-09-28）· 设计稿 §三十四 `O-12` + 施工清单 3-4 · 同族写面先例 `gap set-state`（`H-10`：`--yes` 是命令行确认档，不是批准件）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapReceiptApply,
		},
		// ★ `gap show` —— **单条取全文**（2026-09-28 · 缺口账 `GAP-20260926-15` + 同族 `GAP-20260927-243`）：
		//   只读面（不登记 `danger` ⇒ 按只读幂等档列）· 点名面复用同族 `gapTargetOne`（**账内没有这个 id ⇒ 2**，
		//   与 `set-state` / `note` 同一口径）· 读不到真源 ⇒ 8。实现件 = `family_gap.go:cmdGapShow`。
		{
			path:    []string{"gap", "show"},
			kind:    "GapShow",
			summary: "看缺口：这条说什么，给完整正文（只读 · 一字不截）：正文 / 手搓记录 / 复现 / 检查命令 / 已解证据 / 备注全量出 —— `gap ls` 只印摘要前 40 显示宽，`--json` 也可能被读方截断 · 账内没有这个 id ⇒ 2 · 账读不到 ⇒ 8",
			usage:   "zerg gap show <GAP id|件路径> [--json <字段>]（位置参数给一条件路径 = 按件反查：该件在账里被点到的条目逐条列出 · 件不在仓里 ⇒ 2 · 仓根取不到 ⇒ 8）",
			arity:   "any",
			args:    []string{"缺口 id（**恰好一条** —— 本面只取一条）"},
			fields:  gapShowFields,
			optFields: []string{"hints",
				// ★ 缺口 `GAP-20260926-70`（2026-10-23 · 本枚）：`qid` / `qid_source` —— 单条面的
				//   同一份对应格（与 `gap ls` 同源同形 · 同走可选字段层）。老行 ⇒ 空串不出键。
				"qid", "qid_source"},
			endpoint: "",
			run:      cmdGapShow,
		},
		// ★ `gap hints` —— **正门提示面**（只读 · 2026-10-10 · 缺口 `GAP-20261010-26` ＝ 父
		//   `GAP-20260929-09` 的第二形态「正门 gap/contract 子命令出口」）。逐条给「怎么核 /
		//   怎么复现 / 下一步」的落点提示；真源 = 账内既有 `verify_cmd`/`repro_cmd`（✗ 不新增
		//   真源键）。只读面（不登记 `danger`）· 读不到真源 ⇒ 8。实现件 = `family_gap.go:cmdGapHints`。
		{
			path:     []string{"gap", "hints"},
			kind:     "GapHints",
			summary:  "逐条给「怎么核、怎么复现、下一步去哪」的提示（只读；取自账里已有的复现／验证命令，不新增字段）· `--limit <N>` 只列账内最后 N 条（缺省 20 · 保尾砍头 · 0 = 不分页 · 被砍条数自报）",
			usage:    "zerg gap hints [--limit <N>] [--json <字段>]",
			arity:    "none",
			args:     []string{"（无位置参数：范围 = 整账 —— 要收窄走 `gap ls`）"},
			fields:   gapHintsFields,
			endpoint: "",
			run:      cmdGapHints,
		},
		{
			path:     []string{"gap", "submit"},
			kind:     "GapSubmit",
			summary:  "缺口派活：把指定缺口派成任务并入队（D2 写面 · 要 --confirm=<首个 GAP id>/--yes · 回写关联账）",
			usage:    "zerg gap submit <GAP id> [<GAP id>…] [--slice-id <片>] [--acceptance <判据>]… [--priority <n>] [--dry-run | --confirm=<首个 GAP id> --yes] [--json <字段>]]",
			arity:    "any",
			args:     []string{"GAP id（可多笔 · 顺序即派发顺序）"},
			fields:   []string{"kind", "id", "status", "queued"},
			danger:   &dangerSpec{dangerD2, "首个 GAP id", "把缺口派成任务并入队（可逆：`task cancel` 撤销）", "Mr2109 2026-11-19 拍板 · 缺口记账与派活之间缺显式桥", true, dangerScopeRemote},
			opened:   true,
			endpoint: "POST /api/tasks",
			run:      cmdGapSubmitGuarded,
		},
		{
			path:     []string{"gap", "open-tasks"},
			kind:     "GapOpenTasks",
			summary:  "列「已入账但还没有任务」的缺口（只读 · 一眼看出漏派）",
			usage:    "zerg gap open-tasks [--json <字段>]",
			arity:    "none",
			args:     []string{"（不收位置参数）"},
			fields:   []string{"gap_id", "state", "task_id", "symptom"},
			danger:   nil,
			opened:   true,
			endpoint: "",
			run:      cmdGapOpenTasks,
		},
		{
			path:     []string{"gap", "add"},
			kind:     "GapAdd",
			summary:  "记缺口：新增欠账、记一笔（写面 · 手搓记录 + 验证命令两件必填 · 同 fp 同内容 ⇒ 幂等 0 · 同 fp 内容不同 ⇒ `14` · 审计进 `edit_audit.jsonl`）",
			usage:    "zerg gap add --symptom <一句> --handmade <命令原样> --impact <六值之一> --want-family <族> --want-action <动作> [--want-argv <段>…] [--prio P0|P1|P2] [--state <仍缺|已立项|不做>] --repro-cmd <命令> --verify-cmd <命令> [--verify-absent] [--depends-on <fp>…] [--qid <Q-NNN> [--qid-source <出处锚>]] [--note <注>|--notes <注>|--evidence <注>…] [--by <谁>] [--dry-run] [--yes] [--json <字段>]",
			arity:    "none",
			args:     []string{"（无位置参数：全部走旗标）"},
			fields:   gapAddFields,
			danger:   &dangerSpec{dangerD2, "缺口 fp", "往真源（`<状态目录>/zerg-cli-gaps.jsonl`）追加一行 + 审计一行（可逆：删那一行 / 审计历史行不删）；审计写不进 ⇒ 真源一行不写", "设计-命令面-gap族-v1.0-20260923.md §二.2 · §四 · `H-10`（不要人签：`--yes` 是命令行确认档，不是批准件）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapAdd,
		},
		{
			path:     []string{"gap", "verify"},
			kind:     "GapVerify",
			summary:  "验缺口：跑验证命令、看过了没（写面 · `--dry-run` 只跑只印、恒 0）：过 ⇒ `已解` + `solved_evidence` · 已解又现缺 ⇒ 记 `回归` 并退 1",
			usage:    "zerg gap verify [<GAP id>…] [--all] [--by <谁>] [--evidence <一句话>] [--solved-kind <实现|销案|前提不成立|部分>] [--before-cmd <命令>] [--after-cmd <命令>] [--before-read <读数>] [--after-read <读数>] [--dry-run] [--yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"缺口 id（可重复；与 `--all` 不许同给）"},
			fields:   gapVerifyFields,
			danger:   &dangerSpec{dangerD2, "缺口 id", "改真源里的 `state` / `solved_evidence` / `last_verified_at` + 审计一行（可逆：照审计那一格回写）；判红（`回归`）只在真跑那一态可达", "设计-命令面-gap族-v1.0-20260923.md §二.3 · §三 · `H-10`（判据是机器给的：跑命令看 rc）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapVerify,
		},
		// ★ 批4 第一片（2026-09-28）：`gap verify-one <GAP id>` —— **跑判据即写**（一条一次）。
		//   病（设计稿 §11.4 批4 · §11.2 批2 D1/D2）：`gap verify` 是**批量面**（点名多条 / `--all`），
		//   且只有 `--yes` 那一态写 `last_verified_at` ⇒ 「跑判据即写」没落地（现读账里该格仅 1 条）。
		//   本面 = 一条一次：跑该条的 `verify_cmd`，把 **last_verified_at / last_verify_rc /
		//   verify_tier** 三格写回该条（走本族唯一收口 `gapRewriteOne`：审计先落盘 → 整件重写 →
		//   读回对拍；只重写目标那一行）。
		//   ⚠ 命令名取定 = `verify-one`：`gap verify` 这一格**已被判据批量面占用**（形状/退码一字不许动）
		//   ⇒ 不占用同一条命令树路径（回执 CLI 缺口栏如实点名）。
		//   四条硬纪律：① `--dry-run` 只出计划件（**不跑判据**、不写账 · 恒 0）② 缺 `--yes` 真写 ⇒ fail-closed 2
		//   ③ 该条**无 `verify_cmd`** ⇒ 2 并点名（不当绿）④ 带 shell 元字符（管道/重定向/分号/与或）的判据
		//   **一律拒跑并点名**（不当绿也不当红）。
		{
			path:     []string{"gap", "verify-one"},
			kind:     "GapVerifyOne",
			summary:  "验一条：单条验证一条缺口并把结果写回（写面 · 一条一次）：写 `last_verified_at` / `last_verify_rc` / `verify_tier`（真检查/占位/无）· 只重写目标那一行，审计进 `edit_audit.jsonl` · `--dry-run` 只出计划件、不跑检查、恒 0 · 缺 `--yes` ⇒ 2 · 无 `verify_cmd` ⇒ 2 点名 · 命令含 shell 元字符 ⇒ 拒跑点名",
			usage:    "zerg gap verify-one <GAP id> [--by <谁>] [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"缺口 id（**恰好一条** —— 本面一条一次）"},
			fields:   gapVerifyOneFields,
			danger:   &dangerSpec{dangerD2, "缺口 id", "改真源里的 `last_verified_at` / `last_verify_rc` / `verify_tier` + 审计一行（可逆：照审计那一格回写）；**本面不改 `state`**（改态是 `gap verify` / `set-state` 的事）", "设计-缺口账与自进化-v2.0-20260928.md §11.4 批4 · §11.2 批2 D1/D2 · 同族写面先例 `设计-命令面-gap族-v1.0-20260923.md §二.2/§三/§四`", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapVerifyOne,
		},
		// ★ 批4 第三片（2026-09-28）：`gap regress <件…>` —— **分层回归巡检**（只读面）。
		//   设计出处：`设计-缺口账与自进化-v2.0-20260928.md` §11.4 批4 D3「回归巡检」+ §附录
		//   「巡检条款措辞限缩（35.2 源四）」。病（§11.2 批4 · §11.4）：`verify-one` 一条一次 ⇒
		//   改一件之后无法快速知道「我碰过的那件名下账里那些条还站不站得住」；全跑贵且慢（`M-34`）。
		//   本面 = **只跑被点名件名下**的账（`unit` **精确等值**该件 · 不含模块前缀面），逐条跑其
		//   `verify_cmd`（进程内走同一 `run` 入口 · 不拼 shell 串），逐件汇总六数：
		//   条数 / 实跑 / 通过 / 失败 / 拒跑 / 未跑（被 `--limit` 截掉的 · 缺省 20）。
		//   ★ **声称纪律（本片核心）**：表尾**逐字**声明「本次只覆盖 modification-traversing 级
		//   （只跑了与被改件直接相关的账）；这不等于 safe，也不覆盖非确定性/环境依赖场景」。
		//   某件零条 ⇒ 明写「零条（不是通过）」。
		//   ★ 安全边界：只跑账里那一格命令本身；含 shell 元字符（管道/重定向/分号/与或/反引号/`$`/
		//   括号）⇒ **一律拒跑并点名**（不当绿也不当红）。本面**全只读**（不写账、不写审计、不改态）。
		//   退码：0 全过（含零条 / 全是拒跑）· 1 有条判红（`verify_cmd` rc≠0）· 2 用法错（缺件 /
		//   件不在仓 / `--limit` 非非负整数 / `--json` 不给字段）· 8 真源读不到 / 仓根取不到。
		//   实现件 = `family_gap.go:cmdGapRegress`。
		{
			path:     []string{"gap", "regress"},
			kind:     "GapRegress",
			summary:  "做回归检查、巡检：看有没有坏（只读，一字不写账、不写审计、不改任何 `state`）：只跑被点名件（`unit` 精确等值）名下各条的 `verify_cmd` —— 汇总 件 → 条数/实跑/通过/失败/拒跑/未跑（`--limit` 截掉，缺省 20）· 按状态分栏（仍缺/已派/已立项/已解/回归/不做）· 表尾声明只覆盖「与被改件直接相关」这一层，不等于 safe · 某件零条 ⇒ 明写「零条（不是通过）」· 写面/无检查命令/占位 ⇒ 拒跑 · 命令含 shell 元字符 ⇒ 一律拒跑并点名 · 件不在仓 ⇒ 2 · 账读不到 ⇒ 8",
			usage:    "zerg gap regress <件路径>… [--limit <N>] [--dry-run] [--json <字段>]",
			arity:    "any",
			args:     []string{"件路径（仓内相对路径 · **一个或多个** —— 只这些件名下的账会被跑）"},
			fields:   gapRegressFields,
			endpoint: "",
			run:      cmdGapRegress,
		},
		// ★ 本枚（缺口账 `GAP-20260927-248`）：`gap reread <GAP id>…|--all` —— **判据复跑**（只读面）。
		//   病（`GAP-20260927-248` 逐字）：`solved_evidence` 是**一次性文本**（"现有 75 条非空"）而非
		//   **可重放结果** ⇒ 「已解」条目**是否已回归**机器判不出（只能靠 `gap verify` 现跑，而它自己
		//   又不设防 —— 见 `GAP-20260927-247`）。治法 = 重跑 `solved_evidence` 里的**带键标读数**
		//   （`cmd=<命令> · rc=<真退码> · reading=<关键读数一行>`），与记下的 `rc` / `reading` 逐条对拍：
		//   rc 变 ⇒ `reading_stale`；rc 一致再看 `件:行` 引用的**行内容**（✗ 不判绝对行号 —— 行号会漂）。
		//   ★ 口径（只报告 · 不对拍不进退出码 —— 免得存量陈旧把它变成恒红）：四条读数闭集
		//   `ok` / `reading_stale` / `not_rereadable` / `skipped`；**安全铁律** = 取值命令落在**危险档**
		//   （写面）/ 含 shell 元字符 / 解析不出 / 是本命令自己（自递归）⇒ **一律不执行**（判不准就丢
		//   `not_rereadable`）。★ 只读动作 ⇒ **不挂危险档**（本面只报告 · 一字节都不写真源、不写审计）。
		//   退码：0（含有 `reading_stale`）· 2 用法错（缺目标 / `--all` 与 id 同给 / `--limit` 非非负整数 /
		//   `--json` 不给字段 / 账内没有该 id）· 8 真源读不到。实现件 = `family_gap_reread.go:cmdGapReread`。
		//   ★ 2026-10-05（缺口账 `GAP-20261005-60` 剩面 · 本枚）：新增 `--include-open` —— 把**未闭**
		//   （`state == 仍缺`）条目的 `verify_cmd` 纳入同一套判活读数（可跑 ⇒ ok；元字符 / 占位 / 自递归 /
		//   空 / 解析不出 ⇒ not_rereadable · **不执行**）；解析面在 `parseInvocation` 专用 case 上户口，
		//   dispatch 面按 usage 声明收口（与 `--top` 同形：别族给它会仍退 2，不静默吞）。
		{
			path:     []string{"gap", "reread"},
			kind:     "GapReread",
			summary:  "重跑已解决缺口当初记下的验证命令，看今天的读数是否还一样（只读；不改任何状态）",
			usage:    "zerg gap reread [<GAP id>…] [--all] [--include-open] [--limit <N>] [--json <字段>]",
			arity:    "any",
			args:     []string{"缺口 id（**一条或多条**；与 `--all` 不许同给）"},
			fields:   gapRereadFields,
			endpoint: "",
			run:      cmdGapReread,
		},
		// ★ C0 未闭投影（2026-11-04 · 设计稿 `设计-缺口账视图分离-20261104.md` §4.1 C0）：
		//   把**未闭**（仍缺/已派/已立项/回归）原行逐字节落成 `<状态目录>/zerg-cli-gaps.open.jsonl`
		//   （头行 = 源整件 sha256 ＋ 行数 ＋ 未闭行数 ＋ 生成时刻）—— 派生**加速面**，真源一字不动。
		//   幂等（源未变 ⇒ 零写盘）· 原子（临时件 → rename）· 脏账不落（任一行越界 ⇒ 判红 1）。
		//   读面接入点：`gap ls` 在 `--state` 全落在未闭集里时优先读它，**必校验整件 sha256**，
		//   不一致 ⇒ 回全读 ＋ 告警（读数与退码都不变）。退码：0/1/2/8（2 = 借用档拒执）。
		{
			path: []string{"gap", "export-open"},
			kind: "GapExportOpen",
			// ★ 2026-12-10（Mr2109 拍 A/B 分治）：本命令**存在目的就是落快照件**，
			//   不能像 `gap view` 那样改成默认不写 ⇒ 按门131 规矩登记进危险档 D1（只重生成快照、不碰真源）。
			danger:  &dangerSpec{dangerD2, "状态快照件", "重生成 `state/zerg-cli-gaps.open.jsonl` 快照（真源一字不动 · 原子替换 · 校验不过自动回退全量读账 · 可逆：删该件即回原态）", "Mr2109 2026-12-10 拍：view 走默认零写盘，export-open 的**存在目的就是落快照** ⇒ 按 D2 登记（--yes 才真写）", false, dangerScopeOutRepo},
			summary: "（**写面 · 原子写盘**）把未解决缺口（仍缺/已派/已立项/回归）导出一份快照件，让 `gap ls` 读得更快（快照由账本自动生成、账本一字不动；重复跑结果不变；整份原子替换；校验不过自动回退到全量读账）",
			usage:   "zerg gap export-open [--dry-run | --yes] [--json <字段>]",
			arity:   "none",
			args:    []string{"（无位置参数：要只看不写用 `zerg gap export --dry-run`（只打屏、不写盘、零落件））"},
			fields:  gapExportOpenFields,
			// ★ 2026-12-10：补 opened —— 本命令**有实现**（cmdGapExportOpen）且已进危险档，
			//   登记却是 `opened:false` ⇒ `TestDangerOpenedFace` 判「表 ↔ 实现脱钩」。
			//   它不是"真跑自拒"的占位档，是一个能跑的写面命令 ⇒ opened 应为 true。
			opened:   true,
			endpoint: "",
			run:      cmdGapExportOpen,
		},
		// ★ 缺口 `GAP-20261026-04`（2026-11-05 · P1）：缺口账**三视图** —— 积压 / 趋势 / 不做。
		//   病：主账 99.7% 是已闭条目，`gap ls` 旧缺省全量直出 ⇒ 「还剩什么没解」每次都要在噪声里捞；
		//   趋势与不做清单只能临时翻账。治：三件**只读**视图件（真源一字不动 · 全部现算 · 纯函数）：
		//
		//	缺口-积压.md  只列仍缺（已派/已立项/回归只报数）· 优先级 → 账龄排序
		//	缺口-趋势.tsv 一版一行（日期 / 存量 / 当日新增与闭账 · 活动日集合 = 账内日期，不引入「今天」）
		//	决定-不做.md  只列 `state=不做` + `solved_evidence` 理由
		//
		//   `--check` = 重算后与盘上件**逐字节**比（缺件/不一致 ⇒ 1）；写入原子 + 幂等；脏账不产（1）；
		//   真源读不到 ⇒ 8；借用档 ⇒ 2。实现件 = `family_gap_views.go:cmdGapView`。
		{
			path:     []string{"gap", "view"},
			kind:     "GapView",
			summary:  "生成缺口账三视图（默认**只打屏、零写盘**；`--out <目录>` 才落件；真源一字不动）：积压（只列仍缺）/ 趋势（一版一行）/ 不做（含理由）· `--check` 重算后与盘上件逐字节比（不一致 ⇒ 1）",
			usage:    "zerg gap view [--check] [--out <目录>] [--json <字段>]",
			arity:    "none",
			args:     []string{"（无位置参数：三件成套生成/校验）"},
			fields:   gapViewFields,
			endpoint: "",
			run:      cmdGapView,
		},
		{
			path:     []string{"gap", "export"},
			kind:     "GapExport",
			summary:  "把缺口导出成结转账片段，只列还没解决的（默认只打屏、不写盘；--out <目录> 才会拆文件落盘）",
			usage:    "zerg gap export [--out <目录>] [--json <字段>] [--dry-run | --yes]",
			fields:   gapExportFields,
			danger:   &dangerSpec{dangerD2, "落点目录（`--out`）", "往 `--out <目录>` 拆件落盘（索引件 1 + 页件 N：`缺口总账-<日期>.md` / `-<面>-pNN.md`）；真源 `zerg-cli-gaps.jsonl` 与审计 `edit_audit.jsonl` **一个字不动**（可逆：删掉新落的那些件即回到原状）", "缺口账（2026-09-27）· `ddf57491` 接上 `--out` 真写盘 ⇒ 旧表项无 `danger`，本族写命令一直被 `zerg help` 判成**安全档** ✗ · 同族写面先例 `设计-命令面-gap族-v1.0-20260923.md §二.2/§三/§四` · `H-10`（`--yes` 是命令行确认档，不是批准件）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapExport,
		},
		{
			// ★ 缺口 `GAP-20261013-20`（F30 接线 · 2026-10-15）：`gap diff` —— 缺口账**差集面**（只读对拍）。
			// 实现件 = `family_gap_diff.go:cmdGapDiff`。两份**外部件**（账 jsonl / `gap export` 人面片段）逐格对拍
			// ⇒ 三类差（仅左 · 仅右 · 同 id 不同体 · 逐条点名到 id ＋ 哪一格）。退码 **0/1/2**：
			// 0 = 无差异 · 1 = 有差异（逐条点名）· 2 = 输入取不到 / 格式不对 / 用法错（**不给结论**）。
			// ★ 与同族「真源读不到 ⇒ 8」**不同码**：本面是两份**外部件**的对拍，缺件 / 坏件属**前置/用法面**
			// （派单口径 = 2 ⇒ `exitUsage`）。用法串须写明 `--out`（本命令认它）。
			// ★ `--out <件路径>` 落**报告件**（D2 写面 · ✗ 不写真源、不写审计）：`--dry-run` ⇒ 计划件走 stdout
			// ＋ 一个字节不落（rc 仍照真跑 0/1）；缺 `--yes` ⇒ 2（fail-closed）。
			path:    []string{"gap", "diff"},
			danger:  &dangerSpec{dangerD2, "（报告件落点）", "往 `--out <件路径>` 落差集报告件（✗ 不写缺口真源、✗ 不写审计）—— 可逆：删掉报告件即原状", "cmdtable_gap.go:317-321（`--out` 落报告件 = D2 写面）· family_gap_diff.go:453（缺 `--yes` ⇒ 2）· T68 普查", false, dangerScopeOutRepo},
			kind:    "GapDiff",
			opened:  true,
			summary: "比对两份缺口账或两份导出，列出三类差：只有左边有、只有右边有、同 id 但内容不同（只读）",
			usage:   "zerg gap diff <左件> <右件> [--json <字段>] [--out <件路径> [--dry-run|--yes]]",
			arity:   "any",
			args:    []string{"左件 · 右件（各一份账 jsonl 或 `gap export` 人面片段）"},
			fields:  gapDiffFields,
			run:     cmdGapDiff,
		},
		// ★ 两条**状态写面**（2026-09-26 · 缺口账 `Q-239`：「`gap` 族只有 4 个动作 ⇒ 改态/写口径
		//   没有正门」）。照同族写面（`add` / `verify`）的式样：`--dry-run` 恒 0 / 缺 `--yes`
		//   fail-closed 2 / 审计先落盘（写不进就不写真源）/ `--by`-`--yes`-`--json` 习惯逐字沿用。
		//   实现件 = `family_gap_state.go`（本族**只这两条**用 `--evidence` / `--text` 两枚旗标）。
		{
			path:     []string{"gap", "set-state"},
			kind:     "GapSetState",
			summary:  "改一条缺口的状态（写面；--state 只认 仍缺／已解／不做 三值，闭集外退 2 并逐字印闭集；转已解时写 solved_at 与证据）",
			usage:    "zerg gap set-state <GAP id> --state <仍缺|已解|不做> --evidence <一句话> [--solved-kind <实现|销案|前提不成立|部分>] [--remainder <残面描述>] [--before-cmd <命令串>] [--after-cmd <命令串>] [--judge-cmd <命令串>] [--before-read <cmd=… · rc=… · reading=…>] [--after-read <cmd=… · rc=… · reading=…>] [--by <谁>] [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"缺口 id（**恰好一条** —— 本动作不做批量改态）"},
			fields:   gapSetStateFields,
			danger:   &dangerSpec{dangerD2, "缺口 id", "改真源里的 `state` / `solved_at` / `solved_evidence` + 审计一行（可逆：照审计那一格回写）；`--state` 闭集外 ⇒ 2（一个字节都不写）", "缺口账 `Q-239` · 同族写面先例 `设计-命令面-gap族-v1.0-20260923.md §二.2/§三/§四` · `H-10`（`--yes` 是命令行确认档，不是批准件）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapSetState,
		},
		// ★ 2026-10-09（缺口账 `GAP-20261008-06`/`-07` · 「改 unit / 改 want 均无正门」）：`gap set-unit`
		//   —— **改件面三键（`unit` / `module` / `unit_source`）的正门**。病源：退役后旧 `unit` 指向已退场件
		//   ⇒ 只能往门75 存量豁免表加行（**只增不删**）绕过；有本门后这类条可**归位**。实现件 =
		//   `family_gap_state.go:cmdGapSetUnit`。形制照同族五写面：走唯一收口 `gapRewriteOne`（只重写目标那一行）·
		//   `--dry-run` 恒 0 · 缺 `--yes` fail-closed 2（D2）· `--evidence` 必填（落成 `notes` 一条注）·
		//   `--unit` 不在仓内 ⇒ 默认拒 2（须显式 `--allow-missing-unit`）。
		{
			path:     []string{"gap", "set-unit"},
			kind:     "GapSetUnit",
			summary:  "改归属件：改一条缺口的件面三键（`unit` / `module` / `unit_source` · 写面 · `--dry-run` 恒 0 · 缺 `--yes` ⇒ 2）· `--unit` 必填（仓内相对路径，回答归到哪个文件）· `--module` 缺省按目录前缀推 · `--unit-source` 缺省按形态推（`auto|hand`）· `--evidence` 必填 · `--unit` 不在仓内 ⇒ 默认拒 2（须 `--allow-missing-unit`）· 同 id 同三键 ⇒ 0",
			usage:    "zerg gap set-unit <GAP id> --unit <件路径> [--module <模块前缀>] [--unit-source <auto|hand>] [--allow-missing-unit] --evidence <一句话> [--by <谁>] [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"缺口 id（**恰好一条** —— 本动作不做批量）"},
			fields:   gapSetUnitFields,
			danger:   &dangerSpec{dangerD2, "缺口 id", "改真源那一行的 `unit` / `module` / `unit_source` 三键 + 往 `notes` 追加一条改件留证注 + 审计一行（可逆：照审计那一格回写 · 留证注删掉即回原状；其余键名与值逐字节不变 · 行序不变 · 末行换行不变）；`--unit` 不在仓内且未带 `--allow-missing-unit` / 缺 `--unit` / 缺 `--evidence` / 收到 `--state` ⇒ 2（一个字节都不写）", "缺口账 `GAP-20261008-06`/`-07`（「改 unit 无正门」· 治法）· 同族写面先例 `gap set-state` / `gap note` / `gap assign` / `gap verify-one`（`H-10`：`--yes` 是命令行确认档，不是批准件）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapSetUnit,
		},

		// ★ 2026-10-23（`GAP-20261008-07` · 「want 无 CLI 写面」的治法）：`gap set-want`
		//   —— **改 want 三格（`want_family` / `want_action` / `want_argv`）的正门**。
		//   病源：同族五写面（`set-state` / `note` / `set-unit` / `judge set` / `assign`）都不碰 want 两格
		//   ⇒ 拍板换了方向只能手改盘上真源（绕审计 / 绕账写锁 / 绕一切校验）。
		//   实现件 = `family_gap_state.go:cmdGapSetWant`。形制照同族 `set-unit`：走族内唯一收口
		//   `gapRewriteOne`（写前取锁走**写面落点** `gapLedgerWritePath` · 只重写目标那一行）。
		{
			path:     []string{"gap", "set-want"},
			kind:     "GapSetWant",
			summary:  "改一条缺口的 **want 三格**（`want_family` / `want_action` / `want_argv` · 写面 · `--dry-run` 恒 0 · 缺 `--yes` fail-closed 2）：走唯一收口 `gapRewriteOne`（写前取锁走写面落点 · 只重写目标那一行 · 其余行逐字节不变）· 族名闭集 = 命令树顶层族 ∪ 账内现用原值 · `--evidence` 必填 · `state` 一个字节不动 · 只读借用档硬拒 2",
			usage:    "zerg gap set-want <GAP id> --want-family <族> --want-action <动作> [--want-argv <段>…] --evidence <一句话> [--by <谁>] [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"缺口 id（**恰好一条** —— 本动作不做批量）"},
			fields:   gapSetWantFields,
			danger:   &dangerSpec{dangerD2, "缺口 id", "改真源里的 `want_family` / `want_action` / `want_argv` 三格 + 往 `notes` 追加一条改口径留痕注 + 审计一行（可逆：照审计那一格回写；`state` 逐字不动 · 其余行逐字节不变）", "缺口账 `GAP-20261008-07`（want 无写面 · 治法）· 同族写面先例 `gap set-unit` / `gap judge set`", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapSetWant,
		},
		// ★ 2026-10-10（缺口账 `GAP-20261010-34`）：`gap judge set` —— 账内 ~99 条判据「无鉴别力 /
		//   与 want 无关」，全卡在缺这个「改判据」写面（现读只有 `set-state` 改态、`set-unit` 改件面三键，
		//   两键 `verify_cmd` / `repro_cmd` 无正门）。形制照同族 `set-unit`：走唯一收口 `gapRewriteOne` ·
		//   `--dry-run` 恒 0 · 缺 `--yes` fail-closed 2（D2）· `--evidence` 必填；校验逐字复用 `gap add`
		//   的既有助手（样板值闸 `gapBoilerplateWhy` + 命令树解析面 `gapJudgeArgv`）。实现件 = `family_gap.go:cmdGapJudgeSet`。
		{
			path:     []string{"gap", "judge", "set"},
			kind:     "GapJudgeSet",
			summary:  "改验证：改一条缺口的验证命令与复现命令（`verify_cmd`/`repro_cmd` · 写面 · `--dry-run` 恒 0 · 缺 `--yes` ⇒ 2）：只重写目标那一行，其余行逐字节不变 · `--verify-cmd` 必填（必须是命令树里真有的命令；通用内省型/解析不到/写面/自递归 ⇒ 拒 2）· `--repro-cmd` 缺省保留旧值 · `--evidence` 必填 · 同 id 同两键 ⇒ 0 · 审计进 `edit_audit.jsonl`",
			usage:    "zerg gap judge set <GAP id> --verify-cmd <命令串> [--repro-cmd <命令串>] --evidence <一句话> [--by <谁>] [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"缺口 id（**恰好一条** —— 本动作不做批量）"},
			fields:   gapJudgeSetFields,
			danger:   &dangerSpec{dangerD2, "缺口 id", "改真源里的 `verify_cmd` / `repro_cmd` 两键 + 往 `notes` 追加一条改判据留证注 + 审计一行（可逆：照审计那一格回写 · 留证注删掉即回原状；其余键名与值逐字节不变 · 行序不变 · 末行换行不变）；`--verify-cmd` 是样板值 / 解析不到命令树 / 缺 `--verify-cmd` / 缺 `--evidence` / 收到 `--state` ⇒ 2（一个字节都不写）", "缺口账 `GAP-20261010-34`（账内判据无鉴别力 · 治法的一半）· 同族写面先例 `gap set-state` / `gap set-unit`（`H-10`：`--yes` 是命令行确认档，不是批准件）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapJudgeSet,
		},
		// ★ 批3 第五片（2026-09-28）：`gap bulk set-state` —— **族级批量改态**（一次改 N 条）。
		//   病源 = 缺口账 `GAP-20260926-97`（逐字：想要 `zerg gap-batch-state` · 「一次只能改一个 GAP id
		//   （结账/收版时逐条改态成本高）」）；本片 = 该条点名的治法，**不另开写路**：逐条仍走
		//   `family_gap_state.go:gapRewriteOne` 那一个收口（审计先落盘 → 整件重写 → 写后读回对拍）。
		//   四条硬纪律：① 全量预检先行（任一不合规 ⇒ 整批拒 2 + 逐条点名 + **一字不写**）
		//   ② 逐条改态、逐条写**自己那一行**的 evidence ③ 任一条写失败 ⇒ 当场停手 + 如实报「已改 m/未改 n」
		//   ④ `--dry-run` 恒 0 / 缺 `--yes` fail-closed 2（D2）。实现件 = `family_gap_state.go:cmdGapBulkSetState`。
		{
			path:     []string{"gap", "bulk", "set-state"},
			kind:     "GapBulkSetState",
			summary:  "一次改多条缺口的状态：给一份 JSONL 清单，每行至少 id 与 evidence（写面；先全量预检；状态闭集：仍缺／已解／不做）",
			usage:    "zerg gap bulk set-state <清单件.jsonl> --state <仍缺|已解|不做> [--by <谁>] [--evidence <一句话>] [--solved-kind <实现|销案|前提不成立|部分>] [--before-cmd <命令>] [--after-cmd <命令>] [--before-read <读数>] [--after-read <读数>] [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"清单件路径（**恰好一个** · JSONL：每行至少 `id` 与 `evidence` 两键）"},
			fields:   gapBulkSetStateFields,
			danger:   &dangerSpec{dangerD2, "整批缺口 id（清单件点名的那几条）", "按清单逐条改真源里的 `state` / `solved_at` / `solved_evidence`（逐条写自己的 evidence）+ 审计**逐条**一行（可逆：照审计那一格逐条回写）；任一条不合规 ⇒ 2 且**一个字节都不写**（预检在真写之前）", "批3 第五片（缺口账与自进化 · 2026-09-28）· 缺口账 `GAP-20260926-97`（本片治法逐字）· 同族写面先例 `gap set-state` / `gap assign`（`H-10`：`--yes` 是命令行确认档，不是批准件）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapBulkSetState,
		},
		{
			path:     []string{"gap", "note"},
			kind:     "GapNote",
			summary:  "给一条缺口加备注、写备注（写面：`notes` 数组追加一条 `<时刻> · <谁>：<文本>`）· 不改 `state`（没有 `--state`，收到即拒 2）· 同人同文已在位 ⇒ 0 不写 · 审计进 `edit_audit.jsonl` · `--retract <n|指纹>` 给注打作废标记（`notes_void` 追加，禁真删）",
			usage:    "zerg gap note <GAP id> [--text <一句话> | --retract <n|指纹> | --supersede <n>] [--by <谁>] [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"缺口 id（**恰好一条**）"},
			fields:   gapNoteFields,
			danger:   &dangerSpec{dangerD2, "缺口 id", "往真源那一行的 `notes` 数组追加一条（可逆：删那一格的那一条）+ 审计一行；`state` 逐字不动（改前改后现算对拍）；`--retract <n|指纹>` 只**追加**一条作废标记（`notes_void` · 可逆：删标记那一条）—— **禁真删任何注**，读面按标记过滤", "缺口账 `Q-239` · 同族写面先例同 `gap set-state` · 「注不改态」是本条与 `set-state` 的分工线", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapNote,
		},
		// ★ 批3 第一片（2026-09-28）：`gap assign`（作业单 + 派单登记）—— 让状态机的 `已派` **首次真启用**
		//   （现读 0 条）。设计出处：`设计-缺口账与自进化-v2.0-20260928.md` §11.3（派单登记 = 写 `已派` +
		//   `notes` 记卵号与回执绝对路径）+ §4 判据 2（自派：`已派` 条数 == 在飞卵数 · 作业单必须带占用状态）
		//   + §8 `M-32`（「同改文件只许一路」⇒ `assign` 前先查占用）。
		//   ★ 写面**只走现有改态路径**（`family_gap_state.go:gapRewriteOne` 那一个收口 · 不另开写路）：
		//   `state` → `已派` 与 `notes` 追加登记**同一次**重写、一条审计行。六栏缺一栏 ⇒ 2 并点名缺哪栏。
		//   实现件 = `family_gap_state.go:cmdGapAssign`（写面）/ `family_gap.go:cmdGapAssignLs`（只读面）。
		{
			path:     []string{"gap", "assign"},
			kind:     "GapAssign",
			summary:  "派缺口、分给卵：派单登记（写面 · `--dry-run` 恒 0 · 缺 `--yes` ⇒ 2）：把该条 `state` 改成 `已派` 并在 `notes` 末尾追加一行机读登记（`派单登记 egg=… · receipt=… · allow=… · forbid=… · occupies=… · criterion=… · deadline=…`）· 作业单六栏缺栏拒发（允许面 / 禁碰面 / 占用件 / 出口检查 / 时限 / 该条全文，缺一栏 ⇒ 2 并点名）· 只有 `仍缺`/`已立项` 可派（否则 ⇒ 2 并点名当前 state）· 同件已被另一 `已派` 占住 ⇒ 2 · 同卵号登记已在位 ⇒ 0",
			usage:    "zerg gap assign <GAP id> --egg <卵号> --allow <件清单> --forbid <面> --occupies <件|无> --criterion <出口判据> --deadline <绝对日期> [--receipt <回执绝对路径>] [--by <谁>] [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"缺口 id（**恰好一条** —— 一次只派一条 · 本动作不做批量）"},
			fields:   gapAssignFields,
			danger:   &dangerSpec{dangerD2, "缺口 id", "改真源里的 `state`（→ `已派`）+ 往 `notes` 追加一行派单登记 + 审计一行（可逆：照审计那一格回写 · 登记那一行删掉即回原状）；六栏缺一栏 / 非可派状态 ⇒ 2（一个字节都不写）", "批3 第一片（缺口账与自进化 · 2026-09-28）· 设计稿 §11.3 + §4 判据 2 + §8 `M-32` · 同族写面先例 `gap set-state` / `gap note`（`H-10`：`--yes` 是命令行确认档，不是批准件）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapAssign,
		},
		{
			path:     []string{"gap", "assign", "ls"},
			kind:     "GapAssignLs",
			summary:  "列派出去的缺口、派单记录（只读，不写账、不写审计）：列 `已派` 条与它们的作业单登记（六栏 + 卵号 + 回执 + 登记时刻）· `--egg <卵号>` 收窄 · `--limit <N>` 只列账内最后 N 条（缺省 20 · 保尾砍头 · 0 = 不分页 · 被砍条数自报；`--aging` 只在选中那批里排序）· `--aging` 按登记时刻与时限算超时（降序，最久在前；时限算不出单列「时限不明」不当零）· `--stale` 只列超时未收（无一条 ⇒ rc 0 并明写「无超时派单」）· 表尾回显「已派 N 条 —— 请与平台在飞清单逐条比对」· 零命中 ⇒ 1 · 账读不到 ⇒ 8",
			usage:    "zerg gap assign ls [--egg <卵号>] [--aging] [--stale] [--limit <N>] [--json <字段>]",
			arity:    "none",
			args:     []string{"（无位置参数：收窄走 `--egg`）"},
			fields:   gapAssignListFields,
			opened:   true,
			endpoint: "",
			run:      cmdGapAssignLs,
		},
		// ★ 三段链中段（2026-10-05 · 缺口账 `GAP-20261005-61` · 设计稿 `~/.zerg/state/设计-gap立项正门-20261005.md` §2 乙案 / §3 / §7 U1）：
		//   `仍缺 ──project──▶ 已立项（立项待拍） ──assign──▶ 已派（派单）`。甲案「扩 `set-state` / `bulk`
		//   的 `gapStateSettable` 闭集」已否 ⇒ 本面**只增两条动作**，`set-state` / `bulk` 一字不动 ✗。
		//   实现件 = `family_gap_state.go:cmdGapProject` / `cmdGapUnproject`（共用 `gapProjectRun`）。
		{
			path:     []string{"gap", "project"},
			kind:     "GapProject",
			summary:  "把缺口立项待拍（写面；只接受 仍缺 或 不做 两个源状态，目标恒为 已立项；--evidence 必填）",
			usage:    "zerg gap project <GAP id> --evidence <一句话> [--by <谁>] [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"缺口 id（**恰好一条** —— 本动作不做批量）"},
			fields:   gapProjectFields,
			danger:   &dangerSpec{dangerD2, "缺口 id", "改真源里的 `state`（→ `已立项`）+ `solved_evidence`（**不碰** `solved_at` / `solved_kind`）+ 审计一行（可逆：照审计那一格回写）；源态不在源闭集 / 收到 `--state` / 缺 `--evidence` ⇒ 2（一个字节都不写）", "缺口账 `GAP-20261005-61` · 设计稿 `设计-gap立项正门-20261005.md` §2 乙案 / §3 三段链 / §7 U1 · 同族写面先例 `gap set-state`（`H-10`：`--yes` 是命令行确认档，不是批准件）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapProject,
		},
		{
			path:     []string{"gap", "unproject"},
			kind:     "GapUnproject",
			summary:  "撤销立项：把它退回待处理（写面 · 源只能是 `已立项` → 目标恒 `仍缺`，不收 `--state`）· `--evidence` 必填 · 非 `已立项` ⇒ 拒执 2（印当前 state 与允许源）· 同 id 同态同证据 ⇒ 0 · `--dry-run` 恒 0 · 缺 `--yes` ⇒ 2 · 审计进 `edit_audit.jsonl`",
			usage:    "zerg gap unproject <GAP id> --evidence <一句话> [--by <谁>] [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"缺口 id（**恰好一条** —— 本动作不做批量）"},
			fields:   gapProjectFields,
			danger:   &dangerSpec{dangerD2, "缺口 id", "改真源里的 `state`（→ `仍缺`）+ `solved_evidence`（**不碰** `solved_at` / `solved_kind`）+ 审计一行（可逆：照审计那一格回写）；源态非 `已立项` / 收到 `--state` / 缺 `--evidence` ⇒ 2（一个字节都不写）", "缺口账 `GAP-20261005-61` · 设计稿 `设计-gap立项正门-20261005.md` §2 乙案 / §7 U1（三段链回退面）· 同族写面先例 `gap set-state`（`H-10`：`--yes` 是命令行确认档，不是批准件）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapUnproject,
		},
		// ★ `gap backfill-unit` —— **存量回填三键**（2026-09-28 · 批1 第二片）：第一片只把 `unit` / `module` /
		//   `unit_source` 落进**新落行**（`gap add`），存量 891 条账里没有 ⇒ 件面 / 模块分类在存量面上**无数据**。
		//   本面：`--dry-run` 只印「可抽到 N + 落兜底 M」（**N + M == 账内总条数**）+ 前 5 条预览（只读 · 恒 0）；
		//   `--yes` 逐条**只加三键**（其余键名与值**逐字节不变** · 行序不变 · 末行换行不变 · 已带三键**跳过** ⇒ 幂等）。
		//   抽取值形态逐字复用第一片的 `gapUnitExtract`；退码照现有表（0 成事 / 2 缺 `--yes` / 8 读不到或写不进）。
		//   实现件 = `family_gap.go:cmdGapBackfillUnit`。
		{
			path:     []string{"gap", "backfill-unit"},
			kind:     "GapBackfillUnit",
			summary:  "补归属件：给存量缺口回填三键、说清缺口归哪个文件（`unit`/`module`/`unit_source` · `--dry-run` 恒 0 零副作用（干跑即只读））：印「可抽到 N + 落默认档 M」（N + M == 账内总条数）+ 前 5 条待改预览 · `--yes` 逐条只加三键（其余键名与值逐字节不变 · 行序不变）· 已带三键 ⇒ 跳过、再跑新增 0 行 · 写不进审计 ⇒ 账一个字节不改",
			usage:    "zerg gap backfill-unit [--dry-run | --yes] [--force-recompute] [--json <字段>]",
			arity:    "none",
			args:     []string{"（无位置参数：范围 = **整本账** · 本片不收窄）"},
			fields:   gapBackfillFields,
			danger:   &dangerSpec{dangerD2, "整本缺口账（`<状态目录>/zerg-cli-gaps.jsonl`）", "逐条**只加** `unit` / `module` / `unit_source` 三键（其余键名与值逐字节不变 · 行序不变 · 末行换行不变）+ 审计一行（可逆：删掉新加的那三键即回原状；`--dry-run` 那一态零副作用）", "批1 第二片（存量 891 条回填 · 2026-09-28）· 同族写面先例 `gap add` / `gap verify` / `gap set-state` / `gap note` · `设计-命令面-gap族-v1.0-20260923.md §三 三态纪律` · `H-10`（`--yes` 是命令行确认档，不是批准件）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapBackfillUnit,
		},
		// ★ `gap backfill-qid` —— **qid 结构面**（2026-11-05）：真源 1,597 行只有 40 行带 `qid` ⇒
		//   「版账 `Q-NNN` ↔ 真源 `GAP-…`」的机器可读对应面只是**部分有**。本面把它推到**结构上有**：
		//   ① 表件驱动（`--source <map.tsv>` · 一行 `qid<TAB>gap_id[<TAB>来源]` · **表是唯一取号口** ——
		//      不从 id / 症状 / 任何文本推号，推出来的号就是编的号）的外科式回填：逐条**只加**
		//      `qid` / `qid_source` 两键（其余键名与值逐字节不变 · 行序不变）；已带同号 ⇒ 跳过（幂等）；
		//      同 qid 指两条 / 账内异号 / 号已被占 / 表项与真源脱钩 ⇒ **整本拒执**（14 · 一行不写）。
		//   ② 守门 —— `--check` 同一发判「回填前沿（`--since` > 水位件 `zerg-gap-qid-since` > 已带 qid
		//      行的最大日期）之后入账、且回填后仍缺 qid 的新缺口」⇒ 1 并点名；存量缺号**豁免**
		//      （不因 1,557 条历史欠账永远红 —— 但新账一条也绕不过去）。
		//   实现件 = `family_gap_qid_backfill.go:cmdGapBackfillQid`。
		{
			path:     []string{"gap", "backfill-qid"},
			kind:     "GapBackfillQid",
			summary:  "补 qid：表件驱动给存量缺口回填 `qid`/`qid_source`（`--check` 只读核对 + 守门 · 零写零审计）· 幂等（已带同号 ⇒ changed=0）· 冲突拒执（同 qid 指两条 / 账内异号 / 号被占 ⇒ 14、一行不写）· 字段面逐行对拍（除两键外其余键名与值逐字节不变 · 行序不变）· 守门（水位之后的新缺口缺 qid ⇒ 1 并点名 · 存量豁免）",
			usage:    "zerg gap backfill-qid --source <表件> [--check | --dry-run | --yes] [--since <YYYYMMDD>] [--json <字段>]",
			arity:    "none",
			args:     []string{"（无位置参数：表件走 `--source` · 范围 = 整本账）"},
			fields:   gapQidBackfillFields,
			danger:   &dangerSpec{dangerD2, "整本缺口账（`<状态目录>/zerg-cli-gaps.jsonl`）", "逐条**只加** `qid` / `qid_source` 两键（其余键名与值逐字节不变 · 行序不变 · 末行换行不变）+ 审计一行（可逆：删掉新加的两键即回原状；`--check` / `--dry-run` 那两态零副作用）", "设计-qid启用-20261104.md §9（map.tsv 唯一取号口）/ §10（不许编 qid）· 同族写面先例 `gap backfill-unit` · `H-10`（`--yes` 是命令行确认档，不是批准件）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapBackfillQid,
		},
		// ★ 批2 第一片（2-1 / 2-2 / 2-4）：候选池独立件 —— `gap idea` 两条（**新件** `<状态目录>/zerg-cli-gap-candidates.jsonl`）。
		//   设计出处：`设计-缺口账与自进化-v2.0-20260928.md` §11.3（独立文件 · 不进主账 · 七格字段 · ttl_days=7）
		//   + §9.1 第 1/2 条（立候选池 · `source` 四值 `guard|gate|egg|human`）+ 施工清单 §3 的 2-1/2-2/2-4。
		//   ★ **`gap add` 仍是唯一入账**：这两条一个字都不写 `zerg-cli-gaps.jsonl`（判据：`idea add` 后账行数不变）。
		//   实现件 = `family_gap.go:cmdGapIdeaLs` / `cmdGapIdeaAdd`。
		{
			path:     []string{"gap", "idea", "ls"},
			kind:     "GapIdeaLs",
			summary:  "列想法池、候选池（只读，不写池、不写账、不写审计）：列池内候选（`cid` / `source` / `status` / 落池时刻 / 症状）· `--source` 收窄（四值 `guard|gate|egg|human`，取值表外 ⇒ 2 并点名）· `--limit <N>` 只列落池序最后 N 条（缺省 20 · 保尾砍头 · 0 = 不分页 · 被砍条数自报）· `--json` 走同族信封（`meta.total` / `meta.hits` / `query_ts` / `pool_sha16` + 截断自报）· 池件不在盘上 ⇒ 8 · 零命中 ⇒ 1",
			usage:    "zerg gap idea ls [--source <guard|gate|egg|human>] [--limit <N>] [--json <字段>]",
			arity:    "none",
			args:     []string{"（无位置参数：收窄走 `--source`）"},
			fields:   gapIdeaListFields,
			endpoint: "",
			run:      cmdGapIdeaLs,
		},
		{
			path:     []string{"gap", "idea", "add"},
			kind:     "GapIdeaAdd",
			summary:  "记想法：随手记一条（写面 · `--dry-run` 恒 0 · 缺 `--yes` ⇒ 2）：落一行到 `<状态目录>/zerg-cli-gap-candidates.jsonl`（`cid`/`source`/`raw`/`created_at`/`ttl_days`（缺省 7 · `--ttl-days <N>` 可改）/`status=pending`/`fp`/`want`/`why`/`anchor`/`seen`）· 账一字不动（`gap add` 仍是唯一入账）· 同 source 同 fp ⇒ 幂等 0 · 顺带七日归档（超各自 `ttl_days` 的搬入 `…archive-<日期>.jsonl`）· `--source` 缺省 `human`，取值表外 ⇒ 2 并点名",
			usage:    "zerg gap idea add --symptom <一句> [--want <要什么>] [--why <为什么>] [--anchor <件:行>] [--anchor-rev <rev>] [--kind <缺陷|安全|优化|疑点>] [--observed <现象·同 --symptom>] [--expected <期望>] [--tags <逗号分隔>] [--expect-fail <命令>] [--expect-pass <命令>] [--check] [--ttl-days <N>] [--source <guard|gate|egg|human>] [--unit <件路径>] [--gate-step <步>] [--log-path <件>] [--rc <N>] [--dry-run | --yes] [--json <字段>]",
			arity:    "none",
			args:     []string{"（无位置参数：全部走旗标）"},
			fields:   gapIdeaFields,
			danger:   &dangerSpec{dangerD2, "候选池件（`<状态目录>/zerg-cli-gap-candidates.jsonl`）", "往**候选池**追加一行（可逆：删那一行）+ 顺带把落池超七天的条目搬进同目录归档件；**真源 `zerg-cli-gaps.jsonl` 与审计一个字节都不动**（本面不碰真源 —— 入账仍走 `gap add`）", "设计-缺口账与自进化-v2.0-20260928.md §11.3 + §9.1 第 1/2 条 · 施工清单 `任务清单-缺口账自进化-施工-20260928.md` §3 的 2-1/2-4 · 同族写面先例 `gap add`（`H-10`：`--yes` 是命令行确认档，不是批准件）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapIdeaAdd,
		},
		// ★ T59（2026-11-06 · 建议闭环）：`dispatch`（建议 ⇒ 一条 task）+ `sync`（读 task 状态回写池行）。
		//   设计出处：`<状态目录>/建议闭环-设计-20261106.md`（已拍 · 实施前校正节）。
		//   硬边界：✗ 不新增 `close`/`triage`（`discard` 已覆盖）· ✗ 不动 `promote`/`sweep` 语义。
		{
			path:     []string{"gap", "idea", "dispatch"},
			kind:     "GapIdeaDispatch",
			summary:  "派活：把一条建议派成任务（写面 · `--dry-run` 恒 0 · 缺 `--yes` ⇒ 2）：`POST /api/tasks`（`submitter_ref=<cid>` · 片字段 `slice_id` + `acceptance` 显式声明）⇒ 池行 `status=dispatched` + 记 `task_id`（池行**不删**）· 只有 `status=pending` 可派活（否则 ⇒ 2 并点名当前 status）· 已派过（`dispatched` 且有 `task_id`）⇒ 幂等 0 · task 提交失败 ⇒ rc≠0 且池行**一个字节不动**",
			usage:    "zerg gap idea dispatch <cid> --slice-id <片> [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"候选 id（**恰好一条** —— 本面只取一条）"},
			fields:   gapIdeaDispatchFields,
			danger:   &dangerSpec{dangerD2, "候选池件（`<状态目录>/zerg-cli-gap-candidates.jsonl`）点名那一行 + 主控任务板", "往主控 `POST /api/tasks` 建一条任务（`submitter_ref=<cid>` · 片字段 `slice_id`+`acceptance`）并在池件那一行记 `status=dispatched` / `task_id`（池行**不删**；可逆：任务取消 + 池行 status 改回 `pending`）；**真源 `zerg-cli-gaps.jsonl` 与审计一个字节不动**", "`建议闭环-设计-20261106.md`（已拍 · 实施前校正节）· 同族写面先例 `gap idea add`（`--yes` 是命令行确认档，不是批准件）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapIdeaDispatch,
		},
		// ★ 2026-11-24（意见→任务 · 三阶核证）：`apply` 把核证结论与证据写回池行。
		{
			path:    []string{"gap", "idea", "apply"},
			kind:    "GapIdeaApply",
			summary: "写核证结论：把二阶核实结果与证据写回池行（写面 · `--dry-run` 恒 0 · 缺 `--yes` ⇒ 2）：`verified` 必带证据三格 `E1|E2|E3:cmd:rc:reading`；`unsubstantiated` 必带 `--why`；`undetermined` 必带续期日（缺省 +7d）。旧行不回写（只替换目标行）",
			usage:   "zerg gap idea apply <cid> --verdict <verified|unsubstantiated|undetermined> [--evidence 'E1|E2|E3:cmd:rc:reading'] [--why <句>] [--retry-after +<N>d|RFC3339] [--dry-run | --yes] [--json <字段>]",
			arity:   "any",
			args:    []string{"候选 id（**恰好一条**）"},
			fields:  gapIdeaApplyFields,
			danger: &dangerSpec{
				Level:  dangerD2,
				Target: "候选池件（`<状态目录>/zerg-cli-gap-candidates.jsonl`）点名那一行",
				Effect: "只改点名那一行的核证四键（`verdict`/`evidence`/`retry_after`/`verified_at`）；其余行逐字节不动（读回对拍）",
				Source: "`设计-意见转任务-v0.6-20261124.md` §2 补件1（已定稿）",
				Scope:  dangerScopeOutRepo,
			},
			opened:   true,
			endpoint: "",
			run:      cmdGapIdeaApply,
		},
		// ★ 2026-11-24（意见→任务 · 二阶出片）：`triage` 把 pending 条目按来源分片，落状态目录。
		//   零副作用：只读池件、只写 triage 目录（不调 gapPoolApply）。
		{
			path:    []string{"gap", "idea", "triage"},
			kind:    "GapIdeaTriage",
			summary: "出核证片：把 `pending` 候选按 `source` 分组、3 条/片，落 `<状态目录>/triage/<日期>/`（写盘但**零副作用**：池件一个字节不写 · `--dry-run` 只打印计划 · 缺 `--yes` ⇒ 2）",
			usage:   "zerg gap idea triage [--limit <N>] [--source <guard|gate|egg|human>] [--dry-run | --yes] [--json <字段>]",
			arity:   "any",
			args:    []string{"（无位置参数：全部走旗标）"},
			fields:  gapIdeaTriageFields,
			danger: &dangerSpec{
				Level:  dangerD2,
				Target: "`<状态目录>/triage/<日期>/` 下的新片件",
				Effect: "只新建 triage 片文件；池件、缺口账、任务板**一个字节不动**（可逆：删片目录）",
				Source: "`设计-意见转任务-v0.6-20261124.md` §2 补件1（已定稿）",
				Scope:  dangerScopeOutRepo,
			},
			opened:   true,
			endpoint: "",
			run:      cmdGapIdeaTriage,
		},
		{
			path:     []string{"gap", "idea", "sync"},
			kind:     "GapIdeaSync",
			summary:  "回写：读 task 状态同步池行（写面 · `--dry-run` 恒 0 · 缺 `--yes` ⇒ 2）：现读 `GET /api/tasks` ⇒ `done` 的那些池行置 `status=done` + 记 `close_evidence={cmd,rc,sha16}`；非 `done` 一个字节不改；**读不到 task ⇒ 8 且池行不改**（「读不到」不许当「没完成」）· 目标 = `<cid>` 或 `--all`（`status=dispatched` 且有 `task_id` 的行）",
			usage:    "zerg gap idea sync [<cid> | --all] [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"候选 id（**恰好一条**）或 `--all`（两者同给 ⇒ 2）"},
			fields:   gapIdeaSyncFields,
			danger:   &dangerSpec{dangerD2, "候选池件（`<状态目录>/zerg-cli-gap-candidates.jsonl`）里 `status=dispatched` 的那些行", "把 task 已 `done` 的池行置 `status=done` + 记 `close_evidence`（可逆：status/该格改回）；非 `done` 的行**一个字节不改**；**只读主控任务面、不建任务、不碰真源与审计**", "`建议闭环-设计-20261106.md`（已拍 · 实施前校正节）· 同族写面先例 `gap idea discard`（`--yes` 是命令行确认档，不是批准件）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapIdeaSync,
		},
		// ★ 批2 第二片（2-3 出口面 · 2026-09-28）：候选池三条出口 + 一条读数（设计稿 §11.3「出口」+ §4 判据 1）。
		//   ★ **`promote` 复用 `gap add` 的既有校验（不许绕）**（§11.3 黑体）⇒ 与 `cmdGapAdd` 共用
		//   `family_gap.go:gapAddApply`（六必填 / impact 闭集 / prio 缺省 / 人面禁写 state / 判据命令树解析 /
		//   同 fp 幂等与 `14` / 审计先落盘 / 读回对拍）—— 实现件 = `cmdGapIdeaPromote`。
		{
			path:     []string{"gap", "idea", "show"},
			kind:     "GapIdeaShow",
			summary:  "看这条想法的详情（想法详情 · 只读 · 一字不截）：cid / 来源 / 状态 / 指纹 / 落池时刻 / 存活 / 点名件 / 症状 / 提升后的 `gap_id`（`pool` 与 `ledger` 两边点名）· 没有这个 cid ⇒ 2 · 池件不在盘 ⇒ 8",
			usage:    "zerg gap idea show <cid> [--json <字段>]",
			arity:    "any",
			args:     []string{"候选 id（**恰好一条** —— 本面只取一条）"},
			fields:   gapIdeaShowFields,
			opened:   true,
			endpoint: "",
			run:      cmdGapIdeaShow,
		},
		{
			path:     []string{"gap", "idea", "promote"},
			kind:     "GapIdeaPromote",
			summary:  "转正式账：把想法转缺口（写面 · `--dry-run` 恒 0 · 缺 `--yes` ⇒ 2）：复用 `gap add` 的校验与落账路径（六必填 / `impact` 六值 / 禁写 `state` / 检查命令树解析 / 同 fp 幂等与 `14` / 审计先落盘 / 读回比对，一条不绕）· 只有 `status=pending` 可提升（否则 ⇒ 2 并点名当前 status）· 提升后池行不删：`status=promoted` + 记 `gap_id`",
			usage:    "zerg gap idea promote <cid> [--symptom <症状文本>] --handmade <命令原样> --impact <六值之一> --want-family <族> --want-action <动作> [--want-argv <段>…] [--prio P0|P1|P2] [--state <仍缺|已立项|不做>] --repro-cmd <命令> --verify-cmd <命令> [--note <注>|--notes <注>|--evidence <注>…] [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"候选 id（**恰好一条**）；其余六必填与本族 `gap add` 逐字同款（症状取自池件那一格 `raw`）"},
			fields:   gapIdeaPromoteFields,
			danger:   &dangerSpec{dangerD2, "候选 id（池内一条）+ 缺口 fp", "走 `gap add` 那条路往真源（`<状态目录>/zerg-cli-gaps.jsonl`）追加一行 + 审计一行（可逆：删那一行 / 审计历史行不删），并把池件那一行置 `status=promoted` + 记 `gap_id`（池行**不删**）；池件写不进 ⇒ 退 8 并如实报「正式账已落」", "设计-缺口账与自进化-v2.0-20260928.md §11.3（`promote` **复用 `gap add` 的既有校验（不许绕）**）· 批2 第二片（2026-09-28）· 同族写面先例 `gap add`（`H-10`：`--yes` 是命令行确认档，不是批准件）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapIdeaPromote,
		},
		// ★ IDEA-4（2026-12-10 · Mr2109 拍「去重落地」）：离线去重。
		//   默认 dry-run（只打屏、零写盘）；`--confirm=<本机名> --yes` 才写，且**只改状态不改行数**
		//   （被并行 `status=merged` + `merged_into`，原行保留 ⇒ 可逆：改回 pending 即撤销）。
		{
			path:     []string{"gap", "idea", "dedup"},
			kind:     "GapIdeaDedup",
			summary:  "去重（写面 · 默认 dry-run 恒 0 · `--confirm=<本机名> --yes` 才写）：全池两两比 —— Jaccard ≥ 0.70 且（锚相同或都为空）⇒ **merge**；0.50–0.70 ⇒ **review**（只列不并）；锚不同且都非空 ⇒ **一律不并**（不同落点 = 不同事实）。合并只改被并行的 `status=merged` + `merged_into=<代表 cid>`（代表件取 cid 最小 · **原行不删** · 可逆），并落 `<状态目录>/gap-dedup-map.jsonl` 审计件；真源与 fp 一字不动",
			usage:    "zerg gap idea dedup [--dry-run | --confirm=<本机名> --yes] [--json <字段>]",
			arity:    "none",
			args:     []string{"（无位置参数：全池两两比 · 每 200 行一块）"},
			danger:   &dangerSpec{dangerD3, "本机名", "把被并行 `status` 置 `merged` 并写 `merged_into`（**行不删** · 可逆：改回 `pending` 即撤销）+ 落 `gap-dedup-map.jsonl`；真源一字不动", "IDEA-4 · 实施清单-意见池-20261210.md §4", true, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapIdeaDedup,
		},
		{
			path:     []string{"gap", "idea", "discard"},
			kind:     "GapIdeaDiscard",
			summary:  "标过期：让一条想法过期、丢掉这条（写面 · `--dry-run` 恒 0 · 缺 `--yes` ⇒ 2）：不是删件 —— 池行不删、其余行逐字节不动 · 只有 `status=pending` 可作废（其余 ⇒ 2 并点名当前 status）",
			usage:    "zerg gap idea discard <cid> [--into <任务id|片名>] [--dry-run | --yes] [--json <字段>]",
			arity:    "any",
			args:     []string{"候选 id（**恰好一条**）"},
			fields:   gapIdeaDiscardFields,
			danger:   &dangerSpec{dangerD2, "候选池件（`<状态目录>/zerg-cli-gap-candidates.jsonl`）点名那一行", "把池内该行 `status` 置 `expired`（可逆：照 `gap idea show` 的读数改回 `pending`）；池行**不删**、真源 `zerg-cli-gaps.jsonl` 与审计**一个字节不动**", "设计-缺口账与自进化-v2.0-20260928.md §11.3（出口面 · `status` 四值 `pending|promoted|expired|merged`）· 批2 第二片（2026-09-28）· 同族写面先例 `gap add` / `gap idea add`", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapIdeaDiscard,
		},
		{
			path:     []string{"gap", "idea", "stats"},
			kind:     "GapIdeaStats",
			summary:  "出想法统计（只读、只报告不进退码）：池子统计给各 `status` 计数 + 来源分布（`source` 四值）+ 候选→入账转换率（`promoted/(promoted+expired+pending)`，分母逐字写出）· 池件不在盘 ⇒ 8",
			usage:    "zerg gap idea stats [--json <字段>]",
			arity:    "none",
			args:     []string{"（无位置参数：范围 = 整池）"},
			fields:   gapIdeaStatsFields,
			opened:   true,
			endpoint: "",
			run:      cmdGapIdeaStats,
		},
		// ★ 批2 第三片（2-3 守卫腿 · 2026-10-13）：守卫拦截**回收面**。口径已拍（缺口
		//   `GAP-20260928-174`）：**落点定 control 层**（`core/internal/control/guardlog.go` 记事件）
		//   · **回收面走 `gap idea sweep --source guard`**（拦截点不内联写池）。实现件 = `cmdGapIdeaSweep`。
		{
			path:     []string{"gap", "idea", "sweep"},
			kind:     "GapIdeaSweep",
			summary:  "回收拦截事件、自动收想法：把守卫拦截事件（`<状态目录>/zerg-cli-gap-guard-events.jsonl`）收成候选池条目（写面 · `--dry-run` 恒 0 · 缺 `--yes` ⇒ 2）：逐事件造一行 `source=guard`/`status=pending`（幂等靠池内 `fp`，同 source 同 fp ⇒ 不新增）· `--source` 只认 `guard`（其他值 ⇒ 2 并点名）· 拦截点不内联写池 · 账一字不动 · 顺带七日归档 · 没事件 ⇒ 1 · 池件写不进 ⇒ 8",
			usage:    "zerg gap idea sweep [--source <guard>] [--dry-run | --yes] [--json <字段>]",
			arity:    "none",
			args:     []string{"（无位置参数：全部走旗标）"},
			fields:   gapIdeaSweepFields,
			danger:   &dangerSpec{dangerD2, "候选池件（`<状态目录>/zerg-cli-gap-candidates.jsonl`）", "往**候选池**追加「池里还没有的」守卫拦截候选（可逆：删那些行）+ 顺带把落池超七天的条目搬进同目录归档件；**真源 `zerg-cli-gaps.jsonl` 与守卫事件件一个字节都不动**（本面只读事件件；入账仍走 `gap add`）", "`设计-缺口账与自进化-v2.0-20260928.md` §11.3「三类入口」之二（守卫拦）· 缺口 `GAP-20260928-174`（已拍：落点定 control 层 · 回收面走本命令）· 同族写面先例 `gap idea add`（`H-10`：`--yes` 是命令行确认档，不是批准件）", false, dangerScopeOutRepo},
			opened:   true,
			endpoint: "",
			run:      cmdGapIdeaSweep,
		},
	}
}
